package feature_test

import (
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
	options.Env = config.NewEnv(map[string]string{"RAW_HTML_DISK": "s3", "AWS_BUCKET": "raw"})

	app, err := laravel.New(options)
	if err != nil {
		t.Fatalf("laravel.New: %v", err)
	}
	_ = app.Close()
}
