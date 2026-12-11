// Package agentmessages takes the person's messages to the agent: written
// ones and quick answers.
package agentmessages

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/agent"
	"app/models"
)

// Quick answers are cheap but still run simulations; written messages also
// have a daily cap (agent.LimitError).
var messageLimit = rate.PerMinute(10)

type Message struct {
	Conversation int64  `json:"conversation"`
	Item         int64  `json:"item"`
	Text         string `json:"text"`
	Quick        string `json:"quick"`
}

func (f *Message) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Conversation, rule.Min(int64(0))),
		rule.Field(&f.Item, rule.Min(int64(0))),
		rule.Field(&f.Text, rule.Max(2000)),
		rule.Field(&f.Quick, rule.Max(20)),
	)
}

func Store(r *web.Request) *web.Response {
	form, err := r.Validate[Message]()
	if err != nil {
		return web.Fail(err)
	}
	if strings.TrimSpace(form.Text) == "" && form.Quick == "" {
		return web.Invalid("text", "Write a message, or pick a quick answer.")
	}
	user := models.CurrentUser(r)
	if _, err := rate.Attempt(r, "agent-messages:"+strconv.FormatInt(user.ID, 10), messageLimit); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("text", "That was a lot of messages in a short time. Please wait a little."))
		}
		return web.Fail(err)
	}

	var item *int64
	if form.Item > 0 {
		item = &form.Item
	}
	id, err := agent.Send(r, user, form.Conversation, item, agent.Message{Text: form.Text, Quick: form.Quick})
	var limit agent.LimitError
	switch {
	case errors.Is(err, agent.ErrNotFound):
		return web.Abort(http.StatusNotFound)
	case errors.Is(err, agent.ErrBusy):
		return web.Invalid("text", "The agent is still answering your last message.")
	case errors.As(err, &limit):
		return web.Invalid("text", limit.Error())
	case err != nil:
		return web.Fail(err)
	}

	return web.Redirect(fmt.Sprintf("/agent?conversation=%d", id))
}
