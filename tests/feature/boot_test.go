package feature_test

import (
	"maps"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/bootstrap"
)

func TestTheAppDoesNotStartWithoutTheRawHTMLDisk(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"unknown disk":             {"RAW_HTML_DISK": "nowhere"},
		"s3 without a bucket":      {"RAW_HTML_DISK": "s3"},
		"default without a bucket": {},
	} {
		t.Run(name, func(t *testing.T) {
			options := bootstrap.Options()
			env["QUEUE_CONNECTION"] = "discard" // production refuses sync
			maps.Copy(env, legalEnv)
			options.Env = config.NewEnv(env)

			app, err := laravel.New(options)
			if err == nil {
				_ = app.Close()
				t.Fatal("laravel.New succeeded, want an error about the raw HTML disk")
			}
			if !strings.Contains(err.Error(), "RAW_HTML_DISK") && !strings.Contains(err.Error(), "AWS_BUCKET") {
				t.Errorf("error = %v, want it to name RAW_HTML_DISK or AWS_BUCKET", err)
			}
		})
	}
}

func TestTheAppStartsWithAnExistingRawHTMLDisk(t *testing.T) {
	options := bootstrap.Options()
	options.Env = config.NewEnv(productionEnv(map[string]string{"EMAIL_HMAC_KEY": "a-key-of-its-own-for-the-email-hmacs"}))

	app, err := laravel.New(options)
	if err != nil {
		t.Fatalf("laravel.New: %v", err)
	}
	_ = app.Close()
}

func TestProductionNeedsAnEmailKeyOfItsOwn(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"missing":     {},
		"the app key": {"APP_KEY": "base64:c2FtZS1rZXktZm9yLWJvdGgtb2YtdGhlbS4uLi4uLi4=", "EMAIL_HMAC_KEY": "base64:c2FtZS1rZXktZm9yLWJvdGgtb2YtdGhlbS4uLi4uLi4="},
	} {
		t.Run(name, func(t *testing.T) {
			options := bootstrap.Options()
			env["RAW_HTML_DISK"], env["AWS_BUCKET"], env["QUEUE_CONNECTION"] = "s3", "raw", "discard"
			maps.Copy(env, legalEnv)
			options.Env = config.NewEnv(env)
			app, err := laravel.New(options)
			if err == nil {
				_ = app.Close()
				t.Fatal("laravel.New succeeded, want an error about EMAIL_HMAC_KEY")
			}
			if !strings.Contains(err.Error(), "EMAIL_HMAC_KEY") {
				t.Errorf("error = %v, want it to name EMAIL_HMAC_KEY", err)
			}
			if key := env["EMAIL_HMAC_KEY"]; key != "" && strings.Contains(err.Error(), key) {
				t.Errorf("error = %v, want it without the key", err)
			}
		})
	}
}

// Invite deliveries must run on a queue, apart from the sender's request:
// QUEUE_CONNECTION=sync would make the request's timing tell whether an
// address has an account.
func TestProductionRefusesTheSyncQueue(t *testing.T) {
	options := bootstrap.Options()
	options.Env = config.NewEnv(map[string]string{
		"RAW_HTML_DISK": "s3", "AWS_BUCKET": "raw",
		"EMAIL_HMAC_KEY": "base64:b3duLWtleS1mb3ItZW1haWwtaG1hY3MuLi4uLi4uLi4uLi4=", "QUEUE_CONNECTION": "sync",
	})
	app, err := laravel.New(options)
	if err == nil {
		_ = app.Close()
		t.Fatal("laravel.New succeeded with QUEUE_CONNECTION=sync, want an error")
	}
	if !strings.Contains(err.Error(), "QUEUE_CONNECTION") {
		t.Errorf("error = %v, want it to name QUEUE_CONNECTION", err)
	}
}
