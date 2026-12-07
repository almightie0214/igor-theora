package conversation_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/almightie0214/igor-theora/core/config"
	"github.com/almightie0214/igor-theora/core/conversation"
	"github.com/almightie0214/igor-theora/internal/testdir"
)

func TestFoldersListOneLevelWithoutSecrets(t *testing.T) {
	home := testdir.Home(t)
	e := conversation.New(t.Context(), conversation.Options{Home: home})
	t.Cleanup(e.Close)
	chat := filepath.Join(home, "projects", "p", "conversations", "C-1")
	for _, dir := range []string{"Repo/.git", "repo2/.git", "plain/deep", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(chat, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(chat, "file.txt"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	list, err := e.Folders(chat)
	if err != nil {
		t.Fatal(err)
	}
	want := []conversation.Folder{
		{Name: "plain", Path: filepath.Join(chat, "plain")},
		{Name: "Repo", Path: filepath.Join(chat, "Repo"), Git: true},
		{Name: "repo2", Path: filepath.Join(chat, "repo2"), Git: true},
	}
	if !reflect.DeepEqual(list.Folders, want) || list.Parent != filepath.Dir(chat) || list.Git {
		t.Fatalf("%+v", list)
	}
	secrets, err := config.SecretsDir()
	if err == nil {
		err = os.MkdirAll(secrets, 0700)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Folders(secrets); err == nil {
		t.Fatal("잠긴 폴더를 보여 줌")
	}
	if _, err := e.Folders("relative"); err == nil {
		t.Fatal("상대 경로를 받아들임")
	}
	if roots, err := e.Folders(""); err != nil || len(roots.Folders) == 0 {
		t.Fatal(roots, err)
	}
}
