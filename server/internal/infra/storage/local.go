package storage

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Local 本地磁盘存储。
type Local struct {
	root      string
	publicURL string
}

func NewLocal(root, publicURL string) *Local {
	if root == "" {
		root = "data/storage"
	}
	return &Local{root: root, publicURL: strings.TrimRight(publicURL, "/")}
}

func (l *Local) resolve(path string) (string, error) {
	clean := filepath.Clean(strings.TrimPrefix(path, "/"))
	if clean == "." || strings.HasPrefix(clean, "..") {
		return "", errors.New("invalid storage path")
	}
	full := filepath.Join(l.root, filepath.FromSlash(clean))
	rel, err := filepath.Rel(l.root, full)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", errors.New("invalid storage path")
	}
	return full, nil
}

func (l *Local) Put(_ context.Context, path string, r io.Reader, _ int64, _ string) error {
	full, err := l.resolve(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	f, err := os.Create(full)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(f, r)
	return err
}

func (l *Local) Get(_ context.Context, path string) (io.ReadCloser, error) {
	full, err := l.resolve(path)
	if err != nil {
		return nil, err
	}
	return os.Open(full)
}

func (l *Local) Delete(_ context.Context, path string) error {
	full, err := l.resolve(path)
	if err != nil {
		return err
	}
	return os.Remove(full)
}

func (l *Local) URL(_ context.Context, path string, _ time.Duration) (string, error) {
	if _, err := l.resolve(path); err != nil {
		return "", err
	}
	if l.publicURL != "" {
		return l.publicURL + "/" + strings.TrimPrefix(path, "/"), nil
	}
	return "/storage/" + strings.TrimPrefix(path, "/"), nil
}
