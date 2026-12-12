package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"unicode/utf8"
)

const localPluginStateMaxBytes = 16 << 10

// Local non-credential plugin preferences. The native caller owns the
// private directory and selects the file; scripts never supply a path.
// This does not grant network, device registration or playback capability.
type localPluginState struct {
	mu   sync.Mutex
	path string
}

func validateLocalPluginState(raw []byte) error {
	if len(raw) == 0 || len(raw) > localPluginStateMaxBytes || !utf8.Valid(raw) {
		return errors.New("本機插件狀態大小或編碼無效")
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil || object == nil {
		return errors.New("本機插件狀態必須為 JSON 物件")
	}
	return nil
}

func (s *localPluginState) checkExisting() (bool, error) {
	info, err := os.Lstat(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errors.New("本機插件狀態不是一般檔案")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		return false, errors.New("本機插件狀態權限過寬")
	}
	return true, nil
}

func (s *localPluginState) load() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	exists, err := s.checkExisting()
	if err != nil || !exists {
		return nil, err
	}
	f, err := os.Open(s.path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, localPluginStateMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if err := validateLocalPluginState(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (s *localPluginState) save(raw []byte) error {
	if err := validateLocalPluginState(raw); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.checkExisting(); err != nil {
		return err
	}
	// The caller must use a private native-owned directory, not a location
	// controlled by another process. CreateTemp creates a mode 0600 file.
	f, err := os.CreateTemp(filepath.Dir(s.path), ".plugin-state-*")
	if err != nil {
		return fmt.Errorf("建立本機插件狀態暫存檔: %w", err)
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err = f.Chmod(0600); err != nil {
		return fmt.Errorf("設定本機插件狀態權限: %w", err)
	}
	if n, err := f.Write(raw); err != nil {
		return fmt.Errorf("寫入本機插件狀態: %w", err)
	} else if n != len(raw) {
		return io.ErrShortWrite
	}
	if err = f.Sync(); err != nil {
		return fmt.Errorf("同步本機插件狀態: %w", err)
	}
	if err = f.Close(); err != nil {
		return fmt.Errorf("關閉本機插件狀態: %w", err)
	}
	if err = os.Rename(f.Name(), s.path); err != nil {
		return fmt.Errorf("替換本機插件狀態: %w", err)
	}
	return nil
}
