package social

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/queue"
	"go.laravel.com/urls"
	"go.laravel.com/web"

	"app/internal/domain"
	"app/internal/policy"
	"app/internal/store"
	"app/models"
	"app/services"
)

// MailQueue is the queue invite emails go out from (the account mail's).
const MailQueue = "mail"

// Jobs are the queued jobs of this package.
var Jobs = []any{DeliverInvite{}, PruneInvites{}}

// NewToken returns a new invite token and the hash that is stored for it.
func NewToken() (token string, hash []byte) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	token = base64.RawURLEncoding.EncodeToString(b)

	return token, TokenHash(token)
}

// TokenHash is what the invites table keeps of a token.
func TokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))

	return sum[:]
}

// EmailHMAC is the keyed hash of an address under EMAIL_HMAC_KEY.
func EmailHMAC(ctx context.Context, email string) []byte {
	return domain.EmailHMAC(services.From(ctx).Social.EmailKey, email)
}

// OptOutCode is the opt-out link's part for an address HMAC: the HMAC and a
// signature of it under the same key, so the link works for good without a
// stored token and can't be made up for another address.
func OptOutCode(ctx context.Context, emailHMAC []byte) string {
	enc := base64.RawURLEncoding

	return enc.EncodeToString(emailHMAC) + "." + enc.EncodeToString(optOutSignature(ctx, emailHMAC))
}

// ParseOptOutCode returns the address HMAC of a valid opt-out code.
func ParseOptOutCode(ctx context.Context, code string) ([]byte, bool) {
	enc := base64.RawURLEncoding
	mac, sig, ok := strings.Cut(code, ".")
	if !ok {
		return nil, false
	}
	emailHMAC, err1 := enc.DecodeString(mac)
	given, err2 := enc.DecodeString(sig)
	if err1 != nil || err2 != nil || len(emailHMAC) != sha256.Size {
		return nil, false
	}

	return emailHMAC, subtle.ConstantTimeCompare(given, optOutSignature(ctx, emailHMAC)) == 1
}

func optOutSignature(ctx context.Context, emailHMAC []byte) []byte {
	m := hmac.New(sha256.New, services.From(ctx).Social.EmailKey)
	m.Write([]byte("opt-out:"))
	m.Write(emailHMAC)

	return m.Sum(nil)[:16]
}

// SendInvites queues one job per address, whatever becomes of it: the
// sender's request does the same work for an unknown address, an account,
// an opted-out address and a person who blocked them. The job holds the
// address encrypted with the application key; the plain address is never
// stored.
func SendInvites(ctx context.Context, senderID, recommendationID int64, addresses []string) error {
	for _, address := range addresses {
		sealed, err := crypt.EncryptString(ctx, domain.NormalizeEmail(address))
		if err != nil {
			return err
		}
		if _, err := queue.Dispatch(ctx, DeliverInvite{SenderID: senderID, RecommendationID: recommendationID, Address: sealed}); err != nil {
			return err
		}
	}

	return nil
}

// DeliverInvite delivers a recommendation (or a plain invite, without one)
// to an email address, on the mail queue:
//
//   - opted out: nothing;
//   - a verified account has the address: a friend request (unless they are
//     friends) and the recommendation in their inbox, no email; across a
//     block nothing;
//   - otherwise, within the limits per address: an invite and its email.
//
// The address is in Address encrypted with the application key, decrypted
// only in memory for the send.
type DeliverInvite struct {
	SenderID         int64  `json:"sender_id"`
	RecommendationID int64  `json:"recommendation_id"`
	Address          string `json:"address"`
}

func (DeliverInvite) JobName() string { return "social.invite" }

func (DeliverInvite) JobOptions() queue.Options {
	return queue.Options{
		Queue:   MailQueue,
		Tries:   3,
		Backoff: []time.Duration{10 * time.Second, time.Minute},
		Timeout: time.Minute,
	}
}

func (j DeliverInvite) Handle(ctx context.Context) error {
	address, err := crypt.DecryptString(ctx, j.Address)
	if err != nil {
		slog.WarnContext(ctx, "An invite's address could not be decrypted (APP_KEY changed?); dropped.", "sender", j.SenderID)
		return nil
	}
	err = deliver(ctx, j.SenderID, j.RecommendationID, domain.NormalizeEmail(address))
	if err == nil {
		return nil
	}
	// The provider's error may quote the address; keep it out of the logs
	// and the failed jobs table.
	slog.WarnContext(ctx, "Sending an invite email failed.", "sender", j.SenderID,
		"error", strings.ReplaceAll(err.Error(), address, "[address]"))
	if a := queue.AttemptOf(ctx); a != nil && a.Number() >= j.JobOptions().Tries {
		return queue.Delete()
	}

	return errors.New("sending an invite email failed")
}

func deliver(ctx context.Context, senderID, recommendationID int64, email string) error {
	svc := services.From(ctx)
	st := svc.Store
	emailHMAC := domain.EmailHMAC(svc.Social.EmailKey, email)
	// Accounts made before the HMAC column, or outside accounts.Create,
	// get theirs first, so an address with an account is always found.
	if err := HashEmails(ctx); err != nil {
		return err
	}

	if suppressed, err := st.Suppressed(ctx, emailHMAC); err != nil || suppressed {
		return err
	}
	userID, isAccount, err := st.VerifiedUserByEmailHMAC(ctx, emailHMAC)
	if err != nil {
		return err
	}
	if isAccount {
		return deliverInApp(ctx, senderID, userID, recommendationID)
	}

	sender, err := sender(ctx, senderID)
	if err != nil || sender == nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := st.Lock(ctx, "invite-address:"+base64.RawURLEncoding.EncodeToString(emailHMAC), 0); err != nil {
			return err
		}
		now := date.Now(ctx)
		ok, err := st.MayInviteEmail(ctx, senderID, emailHMAC, now.Add(-30*24*time.Hour), svc.Social.InvitesPerAddress)
		if err != nil || !ok {
			return err
		}
		token, hash := NewToken()
		var rec *int64
		if recommendationID != 0 {
			rec = &recommendationID
		}
		inviteID, err := st.CreateInvite(ctx, hash, senderID, emailHMAC, rec, now.Add(svc.Social.InviteLifetime))
		if err != nil {
			return err
		}
		if rec != nil {
			if err := st.AddInviteRecipient(ctx, recommendationID, inviteID); err != nil {
				return err
			}
		}
		if err := st.RecordInviteEmail(ctx, senderID, emailHMAC); err != nil {
			return err
		}
		message, err := inviteEmail(ctx, sender, recommendationID, token, emailHMAC)
		if err != nil {
			return err
		}

		// Sent inside the transaction: a failed send leaves no invite, and
		// the job tries again.
		return mail.To(mail.Addr(email)).Send(ctx, message)
	})
}

func sender(ctx context.Context, id int64) (*models.User, error) {
	var user models.User
	err := db.From(ctx).QueryRowContext(ctx, `select id, handle, settings from users where id = $1`, id).
		Scan(&user.ID, &user.Handle, &user.Settings)
	if db.IsNotFound(err) {
		return nil, nil
	}

	return &user, err
}

// deliverInApp delivers to an account found by its address: a friend
// request from the sender unless they are friends, and the recommendation in
// the inbox. Across a block, nothing.
func deliverInApp(ctx context.Context, senderID, userID, recommendationID int64) error {
	if senderID == userID {
		return nil
	}

	return Locked(ctx, senderID, userID, func(ctx context.Context, st *store.Store) error {
		rel, err := st.Relation(ctx, senderID, userID)
		if err != nil || rel.Hidden() {
			return err
		}
		if outcome := policy.FriendRequest(rel); outcome == policy.RequestSent {
			if _, err := st.RequestFriend(ctx, senderID, userID, outcome, true); err != nil {
				return err
			}
		}
		if recommendationID == 0 {
			return nil
		}

		return st.AddRecipient(ctx, recommendationID, userID)
	})
}

func inviteEmail(ctx context.Context, sender *models.User, recommendationID int64, token string, emailHMAC []byte) (InviteEmail, error) {
	accept, err := urls.Route(ctx, "invites.show", "token", token)
	if err != nil {
		return InviteEmail{}, err
	}
	optOut, err := urls.Route(ctx, "opt-outs.show", "code", OptOutCode(ctx, emailHMAC))
	if err != nil {
		return InviteEmail{}, err
	}
	m := InviteEmail{
		Language:  sender.StreamSettings().SummaryLanguage,
		Sender:    sender.Handle,
		AcceptURL: accept,
		OptOutURL: optOut,
	}
	if recommendationID != 0 {
		err := db.From(ctx).QueryRowContext(ctx, `
			select coalesce(i.title, ''), coalesce(nullif(s.title, ''), s.url), coalesce(r.note, '')
			from recommendations r join items i on i.id = r.item_id join sources s on s.id = i.source_id
			where r.id = $1`, recommendationID).Scan(&m.Title, &m.Source, &m.Note)
		if err != nil && !db.IsNotFound(err) {
			return m, err
		}
	}

	return m, nil
}

// InviteKey is the session key that holds an invite token while its holder
// signs up.
const InviteKey = "social.invite"

// RememberInvite keeps a valid invite token in the session for the sign-up
// that follows.
func RememberInvite(r *web.Request, token string) {
	r.Session().Put(InviteKey, token)
}

// PendingInvite returns the open invite whose token the session holds.
func PendingInvite(r *web.Request) (store.Invite, bool, error) {
	token, ok := r.Session().Value[string](InviteKey)
	if !ok || token == "" {
		return store.Invite{}, false, nil
	}

	return services.From(r).Store.OpenInvite(r, TokenHash(token))
}

// MayRegister reports whether this request may sign up: sign-up is open, or
// the session holds an open invite and invites open sign-up.
func MayRegister(r *web.Request) (bool, error) {
	svc := services.From(r)
	if svc.Accounts.RegistrationOpen {
		return true, nil
	}
	if !svc.Social.InvitesOpenRegistration {
		return false, nil
	}
	_, ok, err := PendingInvite(r)

	return ok, err
}

// AcceptPendingInvite uses the invite the session holds, if any, for the
// account just made: the two become friends and its recommendation moves to
// the new inbox.
func AcceptPendingInvite(r *web.Request, user *models.User) error {
	invite, ok, err := PendingInvite(r)
	if err != nil || !ok {
		return err
	}
	r.Session().Forget(InviteKey)
	_, err = AcceptInvite(r, invite, user.ID)

	return err
}

// ErrInviteUsed is an invite that can't be used (any more).
var ErrInviteUsed = errors.New("This invite has expired or was already used.")

// AcceptInvite makes the inviter and the person friends and moves the
// invite's recommendation into the person's inbox. Across a block, or for
// one's own invite, it fails as a used invite would.
func AcceptInvite(ctx context.Context, invite store.Invite, userID int64) (inviter int64, err error) {
	err = Locked(ctx, invite.InviterID, userID, func(ctx context.Context, st *store.Store) error {
		rel, err := st.Relation(ctx, userID, invite.InviterID)
		if err != nil {
			return err
		}
		if !Allow(ctx, policy.UseInvite(rel)) {
			return ErrInviteUsed
		}
		accepted, err := st.AcceptInvite(ctx, invite.ID, userID)
		if err != nil {
			return err
		}
		if !accepted {
			return ErrInviteUsed
		}
		_, err = st.MakeFriends(ctx, invite.InviterID, userID)

		return err
	})

	return invite.InviterID, err
}

// ClaimInvites turns the open invites sent to the person's now verified
// address into friend requests from the inviters and recommendations in
// their inbox. It also stores the address's HMAC on the account.
func ClaimInvites(ctx context.Context, user *models.User) error {
	st := services.From(ctx).Store
	emailHMAC := EmailHMAC(ctx, user.Email)
	if err := st.SetEmailHMAC(ctx, user.ID, emailHMAC); err != nil {
		return err
	}
	invites, err := st.OpenInvitesForEmail(ctx, emailHMAC)
	if err != nil {
		return err
	}
	for _, invite := range invites {
		err := Locked(ctx, invite.InviterID, user.ID, func(ctx context.Context, st *store.Store) error {
			rel, err := st.Relation(ctx, invite.InviterID, user.ID)
			if err != nil || rel.Hidden() || rel.Self() {
				return err
			}
			if _, err := st.AcceptInvite(ctx, invite.ID, user.ID); err != nil {
				return err
			}
			if outcome := policy.FriendRequest(rel); outcome == policy.RequestSent {
				_, err = st.RequestFriend(ctx, invite.InviterID, user.ID, outcome, true)
			}

			return err
		})
		if err != nil {
			return err
		}
	}

	return nil
}

// PruneInvites deletes expired invites and fills in the address HMAC of
// accounts made before it existed.
type PruneInvites struct{}

func (PruneInvites) JobName() string { return "social.prune-invites" }

func (PruneInvites) Handle(ctx context.Context) error {
	st := services.From(ctx).Store
	if _, err := st.PruneInvites(ctx, date.Now(ctx)); err != nil {
		return err
	}

	return HashEmails(ctx)
}

// HashEmails stores the address HMAC of accounts that have none yet.
func HashEmails(ctx context.Context) error {
	st := services.From(ctx).Store
	for {
		users, err := st.UsersWithoutEmailHMAC(ctx, 500)
		if err != nil || len(users) == 0 {
			return err
		}
		for id, email := range users {
			if err := st.SetEmailHMAC(ctx, id, EmailHMAC(ctx, email)); err != nil {
				return err
			}
		}
	}
}

// AfterSignIn sends a person who opened an invite link signed out back to
// it once they signed in, to accept it there; nil when there is none.
func AfterSignIn(r *web.Request) *web.Response {
	token, ok := r.Session().Value[string](InviteKey)
	if !ok || token == "" {
		return nil
	}
	if _, open, err := PendingInvite(r); err != nil || !open {
		r.Session().Forget(InviteKey)
		return nil
	}

	return web.RedirectRoute("invites.show", "token", token)
}
