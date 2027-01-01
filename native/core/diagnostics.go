package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const diagnosticLogBytes = 5 * 1024 * 1024

const diagnosticLogBackups = 2

type diagnosticEvent struct {
	HTTPStatus         int       `json:"httpStatus,omitempty"`
	Client             string    `json:"client,omitempty"`
	Protocol           string    `json:"protocol,omitempty"`
	CFRay              string    `json:"cfRay,omitempty"`
	ResponseType       string    `json:"responseType,omitempty"`
	RequestedQuality   int       `json:"requestedQuality,omitempty"`
	Time               time.Time `json:"time"`
	Level              string    `json:"level"`
	Event              string    `json:"event"`
	Source             string    `json:"source,omitempty"`
	DramaID            string    `json:"dramaId,omitempty"`
	DramaTitle         string    `json:"dramaTitle,omitempty"`
	Episode            int       `json:"episode,omitempty"`
	Run                uint64    `json:"run,omitempty"`
	StartSeconds       float64   `json:"startSeconds,omitempty"`
	Host               string    `json:"host,omitempty"`
	OffsetBytes        int64     `json:"offsetBytes,omitempty"`
	TotalBytes         int64     `json:"totalBytes,omitempty"`
	Attempt            int       `json:"attempt,omitempty"`
	Quality            int       `json:"quality,omitempty"`
	AvailableQualities []int     `json:"availableQualities,omitempty"`
	Message            string    `json:"message"`
}

type diagnosticLog struct {
	mu          sync.Mutex
	path        string
	limit       int64
	warningOnce sync.Once
	// Identical warn lines inside a short window collapse to
	// one: parallel background detail backfills failing the
	// same way wrote the same manifest_error three times in
	// one instant (Chen log 2027-01-01, nunuyy deadline x3).
	lastWarn map[string]time.Time
}

func newDiagnosticLog(directory string) *diagnosticLog {
	return &diagnosticLog{path: filepath.Join(directory, "logs", "app.log"), limit: diagnosticLogBytes}
}

func (log *diagnosticLog) write(event diagnosticEvent) error {
	event.Time = time.Now()
	if event.Level == "" {
		event.Level = "error"
	}
	log.mu.Lock()
	defer log.mu.Unlock()
	if event.Level == "warn" {
		key := event.Event + "\x00" + event.Source + "\x00" +
			event.DramaID + "\x00" + event.Message
		if last, ok := log.lastWarn[key]; ok &&
			event.Time.Sub(last) < 5*time.Second {
			return nil
		}
		if log.lastWarn == nil {
			log.lastWarn = map[string]time.Time{}
		}
		// Bound the map: entries older than the window are
		// dead weight once the map grows past a page of keys.
		if len(log.lastWarn) > 512 {
			for k, at := range log.lastWarn {
				if event.Time.Sub(at) >= 5*time.Second {
					delete(log.lastWarn, k)
				}
			}
		}
		log.lastWarn[key] = event.Time
	}
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if int64(len(data)) > log.limit {
		return errors.New("单条诊断日志过大")
	}
	if err := os.MkdirAll(filepath.Dir(log.path), 0700); err != nil {
		return err
	}
	info, err := os.Stat(log.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if info != nil && info.Size()+int64(len(data)) > log.limit {
		if err := log.rotate(); err != nil {
			return err
		}
	}
	file, err := os.OpenFile(log.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	return errors.Join(writeErr, file.Close())
}

func (log *diagnosticLog) rotate() error {
	oldest := log.path + "." + strconv.Itoa(diagnosticLogBackups)
	if err := os.Remove(oldest); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for index := diagnosticLogBackups; index > 0; index-- {
		previous := log.path
		if index > 1 {
			previous += "." + strconv.Itoa(index-1)
		}
		if err := os.Rename(previous, log.path+"."+strconv.Itoa(index)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func redactConfiguredString(cfg *Config, value string) string {
	for _, secret := range []string{cfg.Token, cfg.AESKeyHex, cfg.InterfaceKey, cfg.ParamKey, cfg.ParamIV} {
		if secret = strings.TrimSpace(secret); secret != "" {
			value = strings.ReplaceAll(value, secret, "[redacted]")
		}
	}
	return redactErrorString(value)
}

func (downloader *Downloader) recordDiagnostic(event diagnosticEvent) {
	if downloader == nil || downloader.diagnostics == nil {
		return
	}
	event.Message = truncate(redactConfiguredString(&downloader.cfg, event.Message), 4096)
	event.DramaTitle = truncate(redactConfiguredString(&downloader.cfg, event.DramaTitle), 256)
	if err := downloader.diagnostics.write(event); err != nil {
		downloader.diagnostics.warningOnce.Do(func() {
			fmt.Fprintf(os.Stderr, "診斷日誌儲存失敗：%v\n", publicError(err))
		})
	}
}
