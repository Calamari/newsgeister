package factories

import (
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/factory"

	"app/internal/domain"
	"app/models"
)

var User = factory.New(func(fake *factory.Faker) models.User {
	password := fake.Password()
	handle := strings.ToLower(fake.Alphanumeric(12))

	return models.User{
		Handle:          "reader_" + handle,
		Email:           fake.Unique().Email(),
		EmailVerifiedAt: new(fake.Now()),
		Password:        &password,
		Settings:        db.JSON[domain.Settings]{V: domain.DefaultSettings()},
	}
})

func Unverified(_ *factory.Faker, user *models.User) {
	user.EmailVerifiedAt = nil
}

func Admin(_ *factory.Faker, user *models.User) {
	user.IsAdmin = true
}
