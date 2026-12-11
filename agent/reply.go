package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.laravel.com/date"
	"go.laravel.com/model"
	"go.laravel.com/queue"

	"app/internal/ai"
	llm "app/internal/ai/agent"
	"app/internal/store"
	"app/jobs"
	"app/models"
	"app/services"
)

// Jobs are the agent's queued jobs, for the app's job list.
var Jobs = []any{Reply{}}

// ErrBusy is returned for a message sent while the agent still works on
// the last one.
var ErrBusy = errors.New("the agent is still answering")

// LimitError is returned when the person has sent the agent all the
// messages of the day.
type LimitError struct{ Limit int }

func (e LimitError) Error() string {
	return fmt.Sprintf("You've sent the agent %d messages today, the most there can be. The quick answers still work.", e.Limit)
}

// NoAgent is the notice for a written message without a language model.
const NoAgent = "Written messages need the language model agent, which isn't set up here. The quick answers work without it."

// Message is what the person sends: free text, or the key of a quick
// answer about the conversation's story.
type Message struct {
	Text  string
	Quick string
}

// Send adds the person's message to their conversation (a new one about
// itemID when conversationID is 0) and answers it: quick answers right
// away, written messages through the language model agent in a queued job.
func Send(ctx context.Context, user *models.User, conversationID int64, itemID *int64, m Message) (int64, error) {
	svc := services.From(ctx)
	conversation, story, err := open(ctx, user, conversationID, itemID)
	if err != nil {
		return 0, err
	}
	if conversation.State == store.ConversationPending {
		return conversation.ID, ErrBusy
	}
	id := conversation.ID

	if m.Quick != "" {
		label := QuickAnswerLabel(m.Quick)
		if label == "" || story == nil {
			return id, ErrNotFound
		}
		body, proposals, err := Quick(ctx, user, *story, m.Quick)
		if err != nil {
			return id, err
		}
		if _, err := svc.Store.AddMessage(ctx, id, store.RolePerson, label, nil); err != nil {
			return id, err
		}
		_, err = svc.Store.AddMessage(ctx, id, store.RoleQuick, body, proposals)

		return id, err
	}

	text := strings.TrimSpace(m.Text)
	messages, err := svc.Store.Messages(ctx, id)
	if err != nil {
		return id, err
	}
	if n := len(messages); n > 0 && messages[n-1].Role == store.RoleQuick && messages[n-1].Body == FlagThanks && story != nil {
		if _, err := svc.Store.AddEvalFlagNote(ctx, user.ID, story.ID, text); err != nil {
			return id, err
		}
		if _, err := svc.Store.AddMessage(ctx, id, store.RolePerson, text, nil); err != nil {
			return id, err
		}
		_, err := svc.Store.AddMessage(ctx, id, store.RoleQuick, "Your note goes along with the flag. Thanks.", nil)

		return id, err
	}

	agent := svc.AI.Agent()
	if agent != nil {
		day := date.Now(ctx).UTC().Truncate(24 * time.Hour)
		sent, err := svc.Store.PersonMessagesSince(ctx, user.ID, day)
		if err != nil {
			return id, err
		}
		if sent >= svc.Agent.DailyMessages {
			return id, LimitError{Limit: svc.Agent.DailyMessages}
		}
	}
	if _, err := svc.Store.AddMessage(ctx, id, store.RolePerson, text, nil); err != nil {
		return id, err
	}
	if agent == nil {
		_, err := svc.Store.AddMessage(ctx, id, store.RoleNotice, NoAgent, nil)
		return id, err
	}
	if err := svc.Store.SetConversationState(ctx, id, store.ConversationPending); err != nil {
		return id, err
	}
	_, err = queue.Dispatch(ctx, Reply{ConversationID: id})

	return id, err
}

// open returns the person's conversation and its story, starting a new
// conversation when conversationID is 0.
func open(ctx context.Context, user *models.User, conversationID int64, itemID *int64) (store.Conversation, *Story, error) {
	svc := services.From(ctx)
	var conversation store.Conversation
	if conversationID > 0 {
		c, found, err := svc.Store.Conversation(ctx, user.ID, conversationID)
		if err != nil {
			return c, nil, err
		}
		if !found {
			return c, nil, ErrNotFound
		}
		conversation = c
		itemID = c.ItemID
	}
	var story *Story
	if itemID != nil {
		s, err := LoadStory(ctx, user, *itemID)
		if errors.Is(err, ErrNoStory) && conversationID == 0 {
			return conversation, nil, ErrNotFound
		}
		if err != nil && !errors.Is(err, ErrNoStory) {
			return conversation, nil, err
		}
		if err == nil {
			story = &s
		}
	}
	if conversationID == 0 {
		id, err := svc.Store.CreateConversation(ctx, user.ID, itemID)
		if err != nil {
			return conversation, nil, err
		}
		conversation = store.Conversation{ID: id, UserID: user.ID, ItemID: itemID, State: store.ConversationIdle}
	}

	return conversation, story, nil
}

// Reply has the language model agent answer the conversation's last
// message. A reply that can't come becomes a notice; the job doesn't retry,
// since the person is waiting and can send again.
type Reply struct {
	ConversationID int64 `json:"conversation_id"`
}

func (Reply) JobName() string { return "agent.reply" }

func (Reply) JobOptions() queue.Options {
	return queue.Options{Queue: jobs.QueueAgent, MaxErrors: 1, Timeout: 5 * time.Minute}
}

func (j Reply) Handle(ctx context.Context) error {
	svc := services.From(ctx)
	conversation, found, err := svc.Store.ConversationByID(ctx, j.ConversationID)
	if err != nil || !found || conversation.State != store.ConversationPending {
		return err
	}
	user, err := model.Find[models.User](ctx, conversation.UserID)
	if err != nil {
		return err
	}

	reply, err := answer(ctx, &user, conversation)
	if err != nil {
		slog.WarnContext(ctx, "The agent gave no reply.", "conversation", conversation.ID, "error", err)
		notice := "The agent couldn't answer just now. Try again in a moment, or use the quick answers."
		if errors.Is(err, ai.ErrRefused) {
			notice = "The agent can't help with that. The quick answers still work."
		}
		if _, err := svc.Store.AddMessage(ctx, conversation.ID, store.RoleNotice, notice, nil); err != nil {
			return err
		}
		return svc.Store.SetConversationState(ctx, conversation.ID, store.ConversationFailed)
	}
	if _, err := svc.Store.AddMessage(ctx, conversation.ID, store.RoleAgent, reply.Text, reply.Proposals); err != nil {
		return err
	}

	return svc.Store.SetConversationState(ctx, conversation.ID, store.ConversationIdle)
}

func answer(ctx context.Context, user *models.User, conversation store.Conversation) (llm.Reply, error) {
	svc := services.From(ctx)
	agent := svc.AI.Agent()
	if agent == nil {
		return llm.Reply{}, fmt.Errorf("agent: %w", ai.ErrDisabled)
	}
	messages, err := svc.Store.Messages(ctx, conversation.ID)
	if err != nil {
		return llm.Reply{}, err
	}
	var story *Story
	if conversation.ItemID != nil {
		s, err := LoadStory(ctx, user, *conversation.ItemID)
		if err != nil && !errors.Is(err, ErrNoStory) {
			return llm.Reply{}, err
		}
		if err == nil {
			story = &s
		}
	}

	history := make([]llm.Turn, 0, len(messages))
	for _, m := range messages {
		switch m.Role {
		case store.RolePerson:
			history = append(history, llm.Turn{Person: true, Text: m.Body})
		case store.RoleAgent, store.RoleQuick:
			history = append(history, llm.Turn{Text: m.Body})
		}
	}
	route := svc.AI.Config.Tasks[ai.TaskAgent]

	return agent.Reply(ctx, history, tools{user: user, story: story, maxChars: route.Int("max_chars", 6000)})
}
