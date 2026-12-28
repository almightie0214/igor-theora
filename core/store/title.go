package store

import (
	"database/sql"
	"errors"
	"strings"
)

// FirstTitle is what a conversation goes by until it is named: the start of its first message.
func FirstTitle(body string) string {
	line, _, _ := strings.Cut(body, "\n")
	runes := []rune(HideKeys(strings.TrimSuffix(line, "\r")))
	return string(runes[:min(40, len(runes))])
}

// RenameConversation gives the conversation the name the person chose. Like every name it is without keys, for lists
// and notices on other devices show it as it is.
func (s *Store) RenameConversation(id, title string) error {
	return changedOne(s.exec("UPDATE conversations SET title=? WHERE id=?", HideKeys(title), id))
}

// NameConversation names the conversation unless it goes by another name than was by now.
func (s *Store) NameConversation(id, was, title string) error {
	_, err := s.exec("UPDATE conversations SET title=? WHERE id=? AND title=?", HideKeys(title), id, was)
	return err
}

// Unnamed reads the title, the first message and the last answer of a conversation whose first turn just ended. The answer
// is empty otherwise.
func (s *Store) Unnamed(id string) (title string, first HumanWord, answer string, err error) {
	err = s.db.QueryRow(`SELECT c.title,w.body,coalesce((SELECT body FROM word_comments k WHERE k.conversation_id=c.id AND k.seq=w.seq),''),(SELECT summary FROM events WHERE conversation_id=c.id AND role='assistant' AND kind='turn' ORDER BY id DESC LIMIT 1)
 FROM conversations c JOIN human_words w ON w.conversation_id=c.id AND w.seq=(SELECT min(seq) FROM human_words WHERE conversation_id=c.id)
 WHERE c.id=? AND 1=(SELECT count(*) FROM events WHERE conversation_id=c.id AND role='done' AND NOT coalesce(data->>'stopped',0))
 AND EXISTS(SELECT 1 FROM events WHERE conversation_id=c.id AND role='assistant' AND kind='turn')`, id).Scan(&title, &first.Body, &first.Comments, &answer)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return title, first, answer, err
}
