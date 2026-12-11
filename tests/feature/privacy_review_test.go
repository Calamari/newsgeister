package feature_test

// Regression tests for the phase 8a review: a deletion that can't get
// stuck, an export that can't outlive it, and mail that doesn't reach a
// deleted account.

import (
	"net/url"
	"testing"
	"time"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/mailtest"
	"go.laravel.com/queuetest"
	"go.laravel.com/storage"

	"app/database/factories"
	"app/internal/domain"
	"app/notices"
	"app/privacy"
	"app/services"
	"app/tests"
)

// A subscription row left "pending" by an abandoned checkout, billing off:
// the deletion goes through on its first try instead of failing for good.
func TestAStalePendingSubscriptionDoesNotBlockADeletion(t *testing.T) {
	client := tests.New(t)
	jobs := queuetest.New(client, queuetest.Only(privacy.DeleteAccount{}))
	ana := person(t, client, "ana", withPassword(t, client))
	ctx := client.Context()
	exec(t, ctx, `insert into billing_customers (user_id, provider, provider_customer_id, created_at) values ($1, 'mollie', 'cst_p', now())`, ana.ID)
	exec(t, ctx, `insert into billing_subscriptions (user_id, provider, provider_subscription_id, provider_customer_id, status,
		interval, amount_cents, currency, provider_created_at, created_at, updated_at)
		values ($1, 'mollie', 'sub_p', 'cst_p', 'pending', 'month', 400, 'EUR', now(), now(), now())`, ana.ID)
	signIn(t, client, "ana@example.com")
	client.From("/settings").Post("/settings/deletion", url.Values{"handle": {"ana"}, "password": {deletionPassword}}).AssertRedirect("/")
	pushed := jobs.Pushed[privacy.DeleteAccount]()
	client.Attempt(pushed[0].Job, queuetest.Number(1)).AssertSucceeded()
	client.AssertDatabaseMissing("users", db.Values{"id": ana.ID})
	client.AssertDatabaseHas("billing_subscriptions", db.Values{"provider_subscription_id": "sub_p", "status": "canceled", "ended_by": "app"})

	// No customer left behind for good: without receipts it goes after
	// domain.RetainClosedBillingCustomers.
	client.Travel(domain.RetainClosedBillingCustomers + domain.Day)
	client.Command("privacy:prune").AssertSuccessful()
	client.AssertDatabaseMissing("billing_customers", db.Values{"provider_customer_id": "cst_p"})
	client.AssertDatabaseMissing("billing_subscriptions", db.Values{"provider_subscription_id": "sub_p"})
}

// A deletion that fails all its tries for any reason is queued again by
// the hourly sweep, which deletes the account once the cause is gone; the
// person gets one confirmation.
func TestTheHourlySweepRetriesAFailedDeletion(t *testing.T) {
	client := tests.New(t)
	jobs := queuetest.New(client, queuetest.Only(privacy.DeleteAccount{}))
	emails := mailtest.New(client)
	ana := person(t, client, "ana", withPassword(t, client))
	ctx := client.Context()
	// Something keeps the deletion from working (a lock timeout, a bug).
	exec(t, ctx, `create function refuse_deletion() returns trigger language plpgsql as $$
		begin raise exception 'deletion refused'; end $$`)
	exec(t, ctx, `create trigger refuse_deletion before delete on users for each row execute function refuse_deletion()`)
	signIn(t, client, "ana@example.com")
	client.From("/settings").Post("/settings/deletion", url.Values{"handle": {"ana"}, "password": {deletionPassword}}).AssertRedirect("/")
	pushed := jobs.Pushed[privacy.DeleteAccount]()
	tries := (privacy.DeleteAccount{}).JobOptions().Tries
	for i := 1; i <= tries; i++ {
		client.Attempt(pushed[0].Job, queuetest.Number(i)).AssertFailed()
	}
	client.AssertDatabaseHas("users", db.Values{"id": ana.ID})

	// Within the hour the sweep leaves it to the job.
	if err := privacy.SweepDeletions(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(jobs.Pushed[privacy.DeleteAccount]()); n != 1 {
		t.Fatalf("swept within the hour: %d jobs", n)
	}
	exec(t, ctx, `drop trigger refuse_deletion on users`)
	client.Travel(domain.RetryDeletionsAfter + time.Minute)
	if err := privacy.SweepDeletions(ctx); err != nil {
		t.Fatal(err)
	}
	pushed = jobs.Pushed[privacy.DeleteAccount]()
	if len(pushed) != 2 {
		t.Fatalf("the sweep queued %d jobs, want one more", len(pushed)-1)
	}
	client.Attempt(pushed[1].Job).AssertSucceeded()
	client.AssertDatabaseMissing("users", db.Values{"id": ana.ID})
	// A second run (the first job, retried late) sends no second email.
	client.Attempt(pushed[0].Job).AssertSucceeded()
	if n := len(emails.Sent[privacy.Farewell]()); n != 1 {
		t.Errorf("%d confirmations, want 1", n)
	}
	if err := privacy.SweepDeletions(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(jobs.Pushed[privacy.DeleteAccount]()); n != 2 {
		t.Errorf("the sweep queued a deleted account again: %d jobs", n)
	}
}

// /admin warns about deletions waiting for more than a day.
func TestTheOverviewWarnsAboutWaitingDeletions(t *testing.T) {
	client := tests.New(t)
	ana := person(t, client, "ana")
	admin := client.Create(factories.User.State(factories.Admin))
	exec(t, client.Context(), `update users set deletion_requested_at = now() - interval '25 hours' where id = $1`, ana.ID)
	warnings := client.ActingAs(&admin).Get("/admin").AssertOK().Prop[[]map[string]any]("warnings")
	found := false
	for _, w := range warnings {
		if w["key"] == "deletions" && w["href"] == "/admin/jobs" {
			found = true
		}
	}
	if !found {
		t.Errorf("no warning about the waiting deletion: %v", warnings)
	}
}

// The export job and the deletion job interleave (two workers on the
// privacy queue): the ZIP is written, the account deleted, then the
// export tries to record it. The file is deleted and no link is sent.
func TestAnExportFileDoesNotOutliveTheDeletion(t *testing.T) {
	w := newExportWorld(t)
	client, ctx := w.client, w.client.Context()
	emails := mailtest.New(client)
	svc := services.From(ctx)
	id, err := svc.Store.CreateExport(ctx, w.ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	path, size, err := privacy.Write(ctx, id, &w.ana)
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := crypt.EncryptString(ctx, w.ana.Email)
	if err := (privacy.DeleteAccount{UserID: w.ana.ID, Address: sealed, Language: "en"}).Handle(ctx); err != nil {
		t.Fatal(err)
	}
	disk := storage.Use(svc.Exports.Disk)
	// The deletion deleted the person's whole export folder.
	if ok, _ := disk.Exists(ctx, path); ok {
		t.Error("the file written before the deletion is still there")
	}
	// The export job, finishing late, finds no export to record.
	if ready, err := svc.Store.ExportReady(ctx, id, path, size, time.Now().Add(domain.RetainExports)); err != nil || ready {
		t.Fatalf("ExportReady = %v, %v; want false", ready, err)
	}
	// A file that lands after the deletion is deleted by the daily purge.
	if err := disk.Put(ctx, privacy.ExportFolder(w.ana.ID)+"/late.zip", []byte("zip")); err != nil {
		t.Fatal(err)
	}
	keep := privacy.ExportFolder(w.bob.ID) + "/keep.zip"
	if err := disk.Put(ctx, keep, []byte("zip")); err != nil {
		t.Fatal(err)
	}
	client.Command("privacy:prune").AssertSuccessful()
	if ok, _ := disk.Exists(ctx, privacy.ExportFolder(w.ana.ID)+"/late.zip"); ok {
		t.Error("the purge left a deleted person's export file")
	}
	if ok, _ := disk.Exists(ctx, keep); !ok {
		t.Error("the purge deleted a living person's export file")
	}
	_ = disk.Delete(ctx, keep)
	for _, e := range emails.Sent[notices.Email]() {
		if e.HasTo(w.ana.Email) {
			t.Errorf("mail to the deleted person: %q", e.Mailable.Subject)
		}
	}
}

// The whole export job, run after the deletion: nothing is written, and
// no mail goes out.
func TestAnExportJobAfterTheDeletionDoesNothing(t *testing.T) {
	w := newExportWorld(t)
	client, ctx := w.client, w.client.Context()
	emails := mailtest.New(client)
	svc := services.From(ctx)
	id, err := svc.Store.CreateExport(ctx, w.ana.ID)
	if err != nil {
		t.Fatal(err)
	}
	sealed, _ := crypt.EncryptString(ctx, w.ana.Email)
	if err := (privacy.DeleteAccount{UserID: w.ana.ID, Address: sealed, Language: "en"}).Handle(ctx); err != nil {
		t.Fatal(err)
	}
	if err := (privacy.BuildExport{ExportID: id, Language: "en"}).Handle(ctx); err != nil {
		t.Fatal(err)
	}
	if n := len(emails.Sent[notices.Email]()); n != 0 {
		t.Errorf("%d emails after the deletion", n)
	}
}

// Mail queued for a person before their deletion doesn't reach them when
// it is sent after it; the deletion's confirmation does.
func TestMailToADeletedAccountIsDropped(t *testing.T) {
	client := tests.New(t)
	queuetest.New(client, queuetest.Only(privacy.DeleteAccount{}))
	ana := person(t, client, "ana", withPassword(t, client))
	ctx := client.Context()
	other := &mail.Email{MailableName: "notices.Email", To: []mail.Address{{Email: "ANA@example.com"}}}
	if privacy.Undeliverable(ctx, other) {
		t.Fatal("mail to a living account is held")
	}
	if err := privacy.RequestDeletion(ctx, &ana, "en"); err != nil {
		t.Fatal(err)
	}
	if !privacy.Undeliverable(ctx, other) {
		t.Error("mail to an account being deleted goes out")
	}
	farewell, err := mail.To(mail.Addr("ana@example.com")).Render(ctx, privacy.Farewell{Email: notices.Email{Subject: "s", Heading: "h"}})
	if err != nil {
		t.Fatal(err)
	}
	if privacy.Undeliverable(ctx, farewell) {
		t.Error("the deletion's confirmation is held")
	}
	if privacy.Undeliverable(ctx, &mail.Email{To: []mail.Address{{Email: "bob@example.com"}}}) {
		t.Error("mail to someone else is held")
	}
	client.Travel(domain.RetainGoneAddresses + domain.Day)
	if privacy.Undeliverable(ctx, other) {
		t.Errorf("the address is still held after %s", domain.RetainGoneAddresses)
	}
}
