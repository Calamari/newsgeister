package feature_test

import (
	"testing"

	"go.laravel.com/laraveltest"

	"app/tests"
)

func TestAPingJobRoundTripsThroughTheDatabaseQueue(t *testing.T) {
	client := tests.New(t, laraveltest.Queue("database"))

	client.Command("queue:ping").AssertSuccessful()
	client.AssertDatabaseCount("jobs", 1)

	client.Command("queue:work --stop-when-empty").AssertSuccessful()
	client.AssertDatabaseCount("jobs", 0)
	client.AssertDatabaseCount("failed_jobs", 0)
}
