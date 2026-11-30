package explorer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

type UndoKind uint8

const (
	UndoCreateFolder UndoKind = iota + 1
	UndoCreateFile
	UndoRename
	UndoCopy
	UndoMove
	UndoTrash
)

type UndoAction struct {
	Kind  UndoKind
	Src   string
	Dst   string
	IsDir bool
}

type UndoBatch struct {
	Label   string
	Actions []UndoAction
}

type UndoManager struct {
	undo []UndoBatch
	redo []UndoBatch
	max  int
}

func NewUndoManager(max int) *UndoManager {
	if max <= 0 {
		max = 50
	}
	return &UndoManager{max: max}
}

func (u *UndoManager) Push(label string, actions ...UndoAction) {
	if len(actions) == 0 {
		return
	}
	u.undo = append(u.undo, UndoBatch{Label: label, Actions: actions})
	if len(u.undo) > u.max {
		u.undo = u.undo[len(u.undo)-u.max:]
	}
	u.redo = nil
}

func (u *UndoManager) CanUndo() bool { return len(u.undo) > 0 }
func (u *UndoManager) CanRedo() bool { return len(u.redo) > 0 }

func (u *UndoManager) UndoLabel() string {
	if len(u.undo) == 0 {
		return ""
	}
	return u.undo[len(u.undo)-1].Label
}

func (u *UndoManager) RedoLabel() string {
	if len(u.redo) == 0 {
		return ""
	}
	return u.redo[len(u.redo)-1].Label
}

func (u *UndoManager) Undo(trashFn func(string) (string, error)) (string, error) {
	if len(u.undo) == 0 {
		return "", fmt.Errorf("nothing to undo")
	}
	b := u.undo[len(u.undo)-1]
	u.undo = u.undo[:len(u.undo)-1]

	// Reverse order handles batches cleanly when multiple items were created or moved.
	for i := len(b.Actions) - 1; i >= 0; i-- {
		act := b.Actions[i]
		if err := applyUndo(act); err != nil {
			return "", err
		}
	}
	u.redo = append(u.redo, b)
	return "Undid " + b.Label, nil
}

func (u *UndoManager) Redo(trashFn func(string) (string, error)) (string, error) {
	if len(u.redo) == 0 {
		return "", fmt.Errorf("nothing to redo")
	}
	b := u.redo[len(u.redo)-1]
	u.redo = u.redo[:len(u.redo)-1]

	for i := range b.Actions {
		act := &b.Actions[i]
		if err := applyRedo(act, trashFn); err != nil {
			return "", err
		}
	}
	u.undo = append(u.undo, b)
	return "Redid " + b.Label, nil
}

func applyUndo(act UndoAction) error {
	switch act.Kind {
	case UndoCreateFolder, UndoCreateFile, UndoCopy:
		return os.RemoveAll(act.Dst)
	case UndoRename:
		return os.Rename(act.Dst, act.Src)
	case UndoMove, UndoTrash:
		if _, err := os.Lstat(act.Src); err == nil {
			return fmt.Errorf("cannot restore %q: destination already exists", filepath.Base(act.Src))
		}
		if err := os.MkdirAll(filepath.Dir(act.Src), 0o755); err != nil {
			return err
		}
		if err := movePath(context.Background(), act.Dst, act.Src, act.IsDir); err != nil {
			return err
		}
		if act.Kind == UndoTrash {
			filesDir := filepath.Dir(act.Dst)
			if filepath.Base(filesDir) == "files" {
				infoPath := filepath.Join(filepath.Dir(filesDir), "info", filepath.Base(act.Dst)+".trashinfo")
				_ = os.Remove(infoPath)
			}
		}
		return nil
	}
	return nil
}

func applyRedo(act *UndoAction, trashFn func(string) (string, error)) error {
	switch act.Kind {
	case UndoCreateFolder:
		return os.MkdirAll(act.Dst, 0o755)
	case UndoCreateFile:
		f, err := os.OpenFile(act.Dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		return f.Close()
	case UndoRename:
		return os.Rename(act.Src, act.Dst)
	case UndoMove:
		return movePath(context.Background(), act.Src, act.Dst, act.IsDir)
	case UndoCopy:
		if act.Src == "" {
			return fmt.Errorf("missing copy source for redo")
		}
		info, err := os.Lstat(act.Src)
		if err != nil {
			return err
		}
		if info.IsDir() {
			return copyDirRecursive(context.Background(), act.Src, act.Dst)
		}
		return copyFile(context.Background(), act.Src, act.Dst, info.Mode())
	case UndoTrash:
		if trashFn == nil {
			return fmt.Errorf("trash handler unavailable")
		}
		trashed, err := trashFn(act.Src)
		if err != nil {
			return err
		}
		act.Dst = trashed
		return nil
	}
	return nil
}
