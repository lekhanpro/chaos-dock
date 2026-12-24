package ui

import (
	"context"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestModel_QuitKeys(t *testing.T) {
	model := NewModel(context.Background())

	for _, key := range []tea.Key{{Code: 'q', Text: "q"}, {Code: 'c', Mod: tea.ModCtrl}} {
		_, cmd := model.Update(tea.KeyPressMsg(key))
		if cmd == nil {
			t.Fatalf("expected %q to quit", key)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("expected %q to send QuitMsg", key)
		}
	}

	if _, cmd := model.Update(tea.KeyPressMsg{Code: 'x', Text: "x"}); cmd != nil {
		t.Fatal("expected other keys to be ignored")
	}
}

func TestModel_QuitsWhenContextIsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, ok := NewModel(ctx).Init()().(tea.QuitMsg); !ok {
		t.Fatal("expected QuitMsg after the context is canceled")
	}
}
