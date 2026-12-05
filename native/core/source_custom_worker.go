package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"path/filepath"
	"time"

	"duanjuapp/native/jsworker"
)

func invokeCustomSourceWorker(parent context.Context, script, method string, args []any, host string, pages map[string]string) (map[string]any, error) {
	path, err := hongguoPublicWorkerPath()
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(jsworker.Request{Script: script, Method: method, Args: args, AllowedHost: host, PublicPages: pages})
	if err != nil || len(input) > jsworker.InputLimit {
		return nil, errors.New("JS 工作輸入無效")
	}
	ctx, cancel := context.WithTimeout(parent, 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path)
	cmd.Dir = filepath.Dir(path)
	cmd.Env = []string{"GOMEMLIMIT=64MiB", "GOMAXPROCS=2"}
	cmd.Stdin = bytes.NewReader(input)
	var out hongguoBoundedWorkerOutput
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err = cmd.Run(); err != nil {
		return nil, errors.New("JS 工作程序失敗、逾時或宿主介面不支援")
	}
	if !json.Valid(out.Bytes()) {
		return nil, errors.New("JS 回傳非 JSON")
	}
	return map[string]any{"json": out.String(), "isolation": "desktop-process", "network": host != ""}, nil
}

func invokeVerifiedExternalModuleWorker(parent context.Context, script, method string, args []any, approvedDomains []string) (map[string]any, error) {
	path, err := hongguoPublicWorkerPath()
	if err != nil {
		return nil, err
	}
	input, err := json.Marshal(jsworker.Request{
		Script:          script,
		Method:          method,
		Args:            args,
		ApprovedDomains: approvedDomains,
	})
	if err != nil || len(input) > jsworker.InputLimit {
		return nil, errors.New("外部模組工作輸入無效")
	}
	ctx, cancel := context.WithTimeout(parent, 35*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path)
	cmd.Dir = filepath.Dir(path)
	cmd.Env = []string{"GOMEMLIMIT=64MiB", "GOMAXPROCS=2"}
	cmd.Stdin = bytes.NewReader(input)
	var out hongguoBoundedWorkerOutput
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err = cmd.Run(); err != nil {
		return nil, errors.New("外部模組工作程序失敗、逾時或宿主介面不支援")
	}
	if !json.Valid(out.Bytes()) {
		return nil, errors.New("外部模組回傳非 JSON")
	}
	var parsed map[string]any
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil || parsed == nil {
		return nil, errors.New("外部模組回傳格式必須為 JSON 物件")
	}
	parsed["json"] = out.String()
	parsed["isolation"] = "desktop-process"
	parsed["network"] = len(approvedDomains) > 0
	return parsed, nil
}
