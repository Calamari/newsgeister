package store

import (
	"context"
	"encoding/json"
	"time"

	"app/internal/ai/agent"
)

// Conversation states: pending while the agent's reply is on its way,
// failed when it couldn't come.
const (
	ConversationIdle    = "idle"
	ConversationPending = "pending"
	ConversationFailed  = "failed"
)

// Message roles: the person's messages, the language model agent's
// replies, quick answers (deterministic, made in code) and notices.
const (
	RolePerson = "person"
	RoleAgent  = "agent"
	RoleQuick  = "quick"
	RoleNotice = "notice"
)

// Conversation is one of a person's conversations with the agent, about a
// story or not.
type Conversation struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"-"`
	ItemID    *int64    `json:"itemId"`
	State     string    `json:"state"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// AgentMessage is one message of a conversation.
type AgentMessage struct {
	ID        int64            `json:"id"`
	Role      string           `json:"role"`
	Body      string           `json:"body"`
	Proposals []agent.Proposal `json:"proposals"`
	CreatedAt time.Time        `json:"createdAt"`
}

// CreateConversation starts a conversation of the person.
func (s *Store) CreateConversation(ctx context.Context, userID int64, itemID *int64) (int64, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into agent_conversations (user_id, item_id, created_at, updated_at) values ($1, $2, $3, $3) returning id`,
		userID, itemID, s.now(ctx)).Scan(&id)

	return id, err
}

const conversationColumns = `id, user_id, item_id, state, updated_at`

func scanConversation(row rowScanner) (Conversation, error) {
	var c Conversation
	var item *int64
	err := row.Scan(&c.ID, &c.UserID, &item, &c.State, &c.UpdatedAt)
	c.ItemID = item

	return c, err
}

// Conversation returns the person's conversation; another person's is not
// found.
func (s *Store) Conversation(ctx context.Context, userID, id int64) (Conversation, bool, error) {
	c, err := scanConversation(s.db(ctx).QueryRowContext(ctx, `
		select `+conversationColumns+` from agent_conversations where id = $2 and user_id = $1`, userID, id))
	if isNoRows(err) {
		return c, false, nil
	}

	return c, err == nil, err
}

// ConversationByID returns a conversation whoever's it is, for the reply
// job; requests use Conversation.
func (s *Store) ConversationByID(ctx context.Context, id int64) (Conversation, bool, error) {
	c, err := scanConversation(s.db(ctx).QueryRowContext(ctx, `
		select `+conversationColumns+` from agent_conversations where id = $1`, id))
	if isNoRows(err) {
		return c, false, nil
	}

	return c, err == nil, err
}

// LatestConversation returns the person's latest conversation about the
// item (nil: about no story).
func (s *Store) LatestConversation(ctx context.Context, userID int64, itemID *int64) (Conversation, bool, error) {
	c, err := scanConversation(s.db(ctx).QueryRowContext(ctx, `
		select `+conversationColumns+` from agent_conversations
		where user_id = $1 and item_id is not distinct from $2 order by updated_at desc, id desc limit 1`, userID, itemID))
	if isNoRows(err) {
		return c, false, nil
	}

	return c, err == nil, err
}

// SetConversationState sets the conversation's state.
func (s *Store) SetConversationState(ctx context.Context, id int64, state string) error {
	_, err := s.exec(ctx, `update agent_conversations set state = $2, updated_at = $3 where id = $1`, id, state, s.now(ctx))

	return err
}

// AddMessage adds a message to the conversation.
func (s *Store) AddMessage(ctx context.Context, conversationID int64, role, body string, proposals []agent.Proposal) (int64, error) {
	if proposals == nil {
		proposals = []agent.Proposal{}
	}
	data, err := json.Marshal(proposals)
	if err != nil {
		return 0, err
	}
	now := s.now(ctx)
	var id int64
	err = s.db(ctx).QueryRowContext(ctx, `
		insert into agent_messages (conversation_id, role, body, proposals, created_at) values ($1, $2, $3, $4, $5) returning id`,
		conversationID, role, body, data, now).Scan(&id)
	if err != nil {
		return 0, err
	}
	_, err = s.exec(ctx, `update agent_conversations set updated_at = $2 where id = $1`, conversationID, now)

	return id, err
}

// Messages are the conversation's messages, oldest first.
func (s *Store) Messages(ctx context.Context, conversationID int64) ([]AgentMessage, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select id, role, body, proposals, created_at from agent_messages where conversation_id = $1 order by id`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	messages := []AgentMessage{}
	for rows.Next() {
		var m AgentMessage
		var proposals []byte
		if err := rows.Scan(&m.ID, &m.Role, &m.Body, &proposals, &m.CreatedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(proposals, &m.Proposals); err != nil {
			return nil, err
		}
		messages = append(messages, m)
	}

	return messages, rows.Err()
}

// Message returns a message of one of the person's conversations, with the
// conversation; another person's is not found.
func (s *Store) Message(ctx context.Context, userID, id int64) (AgentMessage, Conversation, bool, error) {
	var m AgentMessage
	var c Conversation
	var proposals []byte
	var item *int64
	err := s.db(ctx).QueryRowContext(ctx, `
		select m.id, m.role, m.body, m.proposals, m.created_at, c.id, c.user_id, c.item_id, c.state, c.updated_at
		from agent_messages m join agent_conversations c on c.id = m.conversation_id
		where m.id = $2 and c.user_id = $1`, userID, id).
		Scan(&m.ID, &m.Role, &m.Body, &proposals, &m.CreatedAt, &c.ID, &c.UserID, &item, &c.State, &c.UpdatedAt)
	if isNoRows(err) {
		return m, c, false, nil
	}
	if err != nil {
		return m, c, false, err
	}
	c.ItemID = item

	return m, c, true, json.Unmarshal(proposals, &m.Proposals)
}

// SaveProposals stores a message's proposals again, after one was applied.
func (s *Store) SaveProposals(ctx context.Context, messageID int64, proposals []agent.Proposal) error {
	data, err := json.Marshal(proposals)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, `update agent_messages set proposals = $2 where id = $1`, messageID, data)

	return err
}

// PersonMessagesSince counts the messages the person wrote to the agent
// since since.
func (s *Store) PersonMessagesSince(ctx context.Context, userID int64, since time.Time) (int, error) {
	var n int
	err := s.db(ctx).QueryRowContext(ctx, `
		select count(*) from agent_messages m join agent_conversations c on c.id = m.conversation_id
		where c.user_id = $1 and m.role = 'person' and m.created_at >= $2`, userID, since.UTC()).Scan(&n)

	return n, err
}

// PruneConversations deletes the conversations untouched since before.
func (s *Store) PruneConversations(ctx context.Context, before time.Time) (int64, error) {
	return s.exec(ctx, `delete from agent_conversations where updated_at < $1`, before.UTC())
}

// CreateEvalFlag records that a person finds an item's scores wrong. The
// admin sees the item and the note, never who flagged it.
func (s *Store) CreateEvalFlag(ctx context.Context, userID, itemID int64, note string) (int64, error) {
	var id int64
	err := s.db(ctx).QueryRowContext(ctx, `
		insert into eval_flags (item_id, user_id, note, created_at) values ($1, $2, $3, $4) returning id`,
		itemID, userID, text(note), s.now(ctx)).Scan(&id)

	return id, err
}

// AddEvalFlagNote sets the note of the person's latest flag of the item.
func (s *Store) AddEvalFlagNote(ctx context.Context, userID, itemID int64, note string) (bool, error) {
	n, err := s.exec(ctx, `
		update eval_flags set note = $3 where id = (
			select id from eval_flags where user_id = $1 and item_id = $2 order by id desc limit 1)`,
		userID, itemID, note)

	return n > 0, err
}

// EvalFlag is a reader's flag as the admin sees it.
type EvalFlag struct {
	ID        int64     `json:"id"`
	ItemID    int64     `json:"itemId"`
	Title     string    `json:"title"`
	Source    string    `json:"source"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"createdAt"`
}

// OpenEvalFlags are the flags no admin has handled, newest first.
func (s *Store) OpenEvalFlags(ctx context.Context, limit int) ([]EvalFlag, error) {
	rows, err := s.db(ctx).QueryContext(ctx, `
		select f.id, f.item_id, coalesce(i.title, ''), coalesce(nullif(so.title, ''), so.url), coalesce(f.note, ''), f.created_at
		from eval_flags f join items i on i.id = f.item_id join sources so on so.id = i.source_id
		where f.handled_at is null order by f.id desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	flags := []EvalFlag{}
	for rows.Next() {
		var f EvalFlag
		if err := rows.Scan(&f.ID, &f.ItemID, &f.Title, &f.Source, &f.Note, &f.CreatedAt); err != nil {
			return nil, err
		}
		flags = append(flags, f)
	}

	return flags, rows.Err()
}

// HandleEvalFlags marks the open flags of the item handled.
func (s *Store) HandleEvalFlags(ctx context.Context, itemID int64) error {
	_, err := s.exec(ctx, `update eval_flags set handled_at = $2 where item_id = $1 and handled_at is null`, itemID, s.now(ctx))

	return err
}
