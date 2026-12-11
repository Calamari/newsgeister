package social

import (
	"context"
	"crypto/hkdf"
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
	m := hmac.New(sha256.New, optOutKey(services.From(ctx).Social.EmailKey))
	m.Write(emailHMAC)

	return m.Sum(nil)[:16]
}

// optOutKey is the opt-out links' own key, derived from EMAIL_HMAC_KEY, so
// a signature can never be an address HMAC or the other way round.
func optOutKey(emailKey []byte) []byte {
	key, err := hkdf.Key(sha256.New, emailKey, nil, "newsgeister opt-out", sha256.Size)
	if err != nil {
		// Only for a length hkdf can't make; sha256.Size always fits.
		panic(err)
	}

	return key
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
// to an email address, on the mail queue. The same rules hold whoever has
// the address:
//
//   - opted out, or over the limits per address (one delivery per sender
//     and address ever, InvitesPerAddress per address in 30 days): nothing;
//   - a verified account has the address: what DeliverByEmail allows (the
//     recommendation in their inbox, and a request the sender can't see if
//     nothing is between them), no email; across a block, or when they
//     declined the sender, nothing;
//   - otherwise: an invite and its email.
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
	sender, err := sender(ctx, senderID)
	if err != nil || sender == nil {
		return err
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		if err := lockAddress(ctx, emailHMAC); err != nil {
			return err
		}
		ok, err := mayDeliver(ctx, senderID, emailHMAC)
		if err != nil || !ok {
			return err
		}
		if err := st.RecordInviteEmail(ctx, senderID, emailHMAC); err != nil {
			return err
		}
		userID, isAccount, err := st.VerifiedUserByEmailHMAC(ctx, emailHMAC)
		if err != nil {
			return err
		}
		if isAccount {
			return deliverToAccount(ctx, senderID, userID, recommendationID)
		}

		now := date.Now(ctx)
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
		message, err := inviteEmail(ctx, sender, recommendationID, token, emailHMAC)
		if err != nil {
			return err
		}

		// Sent inside the transaction: a failed send leaves no invite, and
		// the job tries again.
		return mail.To(mail.Addr(email)).Send(ctx, message)
	})
}

// lockAddress makes deliveries to one address take turns until the
// transaction ends (taken before any pair's lock).
func lockAddress(ctx context.Context, emailHMAC []byte) error {
	return services.From(ctx).Store.Lock(ctx, "invite-address:"+base64.RawURLEncoding.EncodeToString(emailHMAC), 0)
}

// mayDeliver applies the limits per address to a delivery from the sender,
// whoever has the address: one per sender and address ever, and
// InvitesPerAddress per address in 30 days from anyone.
func mayDeliver(ctx context.Context, senderID int64, emailHMAC []byte) (bool, error) {
	svc := services.From(ctx)

	return svc.Store.MayInviteEmail(ctx, senderID, emailHMAC, date.Now(ctx).Add(-30*24*time.Hour), svc.Social.InvitesPerAddress)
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

// deliverToAccount delivers an email invite to the account that has the
// address. It never makes friends or answers a request: with nothing
// between the two, a request from the sender that the sender can't see;
// friends, or a request either way, the inbox only; across a block, or
// when the account declined the sender, nothing.
func deliverToAccount(ctx context.Context, senderID, userID, recommendationID int64) error {
	if senderID == userID {
		return nil
	}

	return Locked(ctx, senderID, userID, func(ctx context.Context, st *store.Store) error {
		rel, err := st.Relation(ctx, senderID, userID)
		if err != nil || !policy.DeliverByEmail(rel) {
			return err
		}
		if !rel.Friends {
			d, err := st.DeliverByEmail(ctx, senderID, userID)
			if err != nil || d == store.DeliverNothing {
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

// HoldsInvite reports whether the session holds an invite token, open or
// not.
func HoldsInvite(r *web.Request) bool {
	token, ok := r.Session().Value[string](InviteKey)

	return ok && token != ""
}

// PendingInvite returns the open invite whose token the session holds.
func PendingInvite(r *web.Request) (store.Invite, bool, error) {
	return pendingInvite(r, r)
}

func pendingInvite(ctx context.Context, r *web.Request) (store.Invite, bool, error) {
	token, ok := r.Session().Value[string](InviteKey)
	if !ok || token == "" {
		return store.Invite{}, false, nil
	}

	return services.From(ctx).Store.OpenInvite(ctx, TokenHash(token))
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

// SignUp makes an account with create and uses the invite the session
// holds, if any, in one transaction: the two become friends and its
// recommendation moves to the new inbox. While sign-up is closed the invite
// is what lets the person in, so when it can't be used (someone used it
// first) nothing is made and ErrInviteUsed returns; with sign-up open the
// account is made anyway.
func SignUp(r *web.Request, create func(ctx context.Context) (*models.User, error)) (*models.User, error) {
	var user *models.User
	err := db.Transaction(r, func(ctx context.Context) error {
		var err error
		if user, err = create(ctx); err != nil {
			return err
		}
		invite, ok, err := pendingInvite(ctx, r)
		if err != nil || !ok {
			if err == nil && !services.From(r).Accounts.RegistrationOpen {
				err = ErrInviteUsed
			}
			return err
		}
		_, err = AcceptInvite(ctx, invite, user.ID)
		if errors.Is(err, ErrInviteUsed) && services.From(r).Accounts.RegistrationOpen {
			err = nil
		}

		return err
	})
	if err == nil || errors.Is(err, ErrInviteUsed) {
		r.Session().Forget(InviteKey)
	}
	if err != nil {
		return nil, err
	}

	return user, nil
}

// ErrInviteUsed is an invite that can't be used (any more).
var ErrInviteUsed = errors.New("This invite was already used, or has expired. Ask for a new one.")

// AcceptInvite makes the inviter and the person friends and moves the
// invite's recommendation into the person's inbox. Across a block, for
// one's own invite, or for an invite someone used first, it fails with
// ErrInviteUsed.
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

// errSkip rolls back one invite's claim.
var errSkip = errors.New("skip")

// ClaimInvites delivers the open invites sent to the person's now verified
// address as DeliverInvite would have to an account (never a friendship),
// and stores the address's HMAC on the account.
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
		err := db.Transaction(ctx, func(ctx context.Context) error {
			if err := lockAddress(ctx, emailHMAC); err != nil {
				return err
			}
			return Locked(ctx, invite.InviterID, user.ID, func(ctx context.Context, st *store.Store) error {
				rel, err := st.Relation(ctx, invite.InviterID, user.ID)
				if err != nil || !policy.DeliverByEmail(rel) {
					return err
				}
				// The invite moves its recommendation into the inbox.
				accepted, err := st.AcceptInvite(ctx, invite.ID, user.ID)
				if err != nil || !accepted {
					return err
				}
				if rel.Friends {
					return nil
				}
				d, err := st.DeliverByEmail(ctx, invite.InviterID, user.ID)
				if err == nil && d == store.DeliverNothing {
					err = errSkip
				}

				return err
			})
		})
		if err != nil && !errors.Is(err, errSkip) {
			return err
		}
	}

	return nil
}

// PruneInvites deletes expired invites and the uses of daily limits that no
// longer count, and fills in the address HMAC of accounts made before it
// existed.
type PruneInvites struct{}

func (PruneInvites) JobName() string { return "social.prune-invites" }

func (PruneInvites) Handle(ctx context.Context) error {
	st := services.From(ctx).Store
	now := date.Now(ctx)
	if _, err := st.PruneInvites(ctx, now); err != nil {
		return err
	}
	if _, err := st.PruneLimitUses(ctx, now); err != nil {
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
