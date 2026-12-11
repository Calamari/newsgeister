package services

import "go.laravel.com/config"

// AppName is the app's name when APP_NAME is unset. The framework's own
// default ("Laravel") would otherwise show in the legal pages, the emails'
// sender and the session cookie's name.
const AppName = "NewsGeister"

// ConfigureApp gives the app its own name when APP_NAME is unset, and the
// values the framework derives from the name (the mail sender's name, the
// session cookie, the cache prefix) unless they are set themselves.
func ConfigureApp(cfg *config.Config, env *config.Env) {
	if _, ok := env.Lookup("APP_NAME"); ok {
		return
	}
	cfg.App.Name = AppName
	if _, ok := env.Lookup("MAIL_FROM_NAME"); !ok {
		cfg.Mail.FromName = AppName
	}
	if _, ok := env.Lookup("SESSION_COOKIE"); !ok {
		cfg.Session.Cookie = "newsgeister_session"
	}
	if _, ok := env.Lookup("CACHE_PREFIX"); !ok {
		cfg.Cache.Prefix = "newsgeister_cache_"
	}
}
