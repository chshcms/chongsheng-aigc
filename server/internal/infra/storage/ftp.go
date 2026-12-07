package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/jlaffaye/ftp"
)

// FTP FTP 存储：上传到 FTP 服务器，访问地址依赖 PublicBaseURL 指向的 Web 服务。
type FTP struct {
	host      string
	port      int
	user      string
	pass      string
	prefix    string
	publicURL string
	timeout   time.Duration
}

// NewFTP 构造 FTP 存储。
func NewFTP(cfg Config) *FTP {
	port := cfg.FTPPort
	if port <= 0 {
		port = 21
	}
	return &FTP{
		host:      strings.TrimSpace(cfg.FTPHost),
		port:      port,
		user:      strings.TrimSpace(cfg.FTPUser),
		pass:      cfg.FTPPass,
		prefix:    strings.Trim(strings.TrimSpace(cfg.FTPPrefix), "/"),
		publicURL: strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/"),
		timeout:   30 * time.Second,
	}
}

func (f *FTP) dial() (*ftp.ServerConn, error) {
	if f.host == "" {
		return nil, errors.New("FTP 未配置主机地址")
	}
	addr := fmt.Sprintf("%s:%d", f.host, f.port)
	conn, err := ftp.Dial(addr, ftp.DialWithTimeout(f.timeout), ftp.DialWithShutTimeout(f.timeout))
	if err != nil {
		return nil, err
	}
	if err := conn.Login(f.user, f.pass); err != nil {
		_ = conn.Quit()
		return nil, err
	}
	return conn, nil
}

// cleanPath 规范化对象路径并做穿越防护，返回 FTP 上的绝对路径（含 prefix）。
func (f *FTP) cleanPath(p string) (string, error) {
	clean := path.Clean(strings.TrimPrefix(p, "/"))
	if clean == "." || strings.HasPrefix(clean, "..") {
		return "", errors.New("invalid storage path")
	}
	if f.prefix != "" {
		return "/" + f.prefix + "/" + clean, nil
	}
	return "/" + clean, nil
}

// ensureDirs 递归创建父目录。
func (f *FTP) ensureDirs(conn *ftp.ServerConn, dir string) error {
	dir = path.Clean(strings.TrimPrefix(dir, "/"))
	if dir == "." || dir == "" {
		return nil
	}
	parts := strings.Split(dir, "/")
	cur := ""
	for _, part := range parts {
		cur = path.Join(cur, part)
		if err := conn.MakeDir("/" + cur); err != nil {
			// 目录已存在时 MakeDir 也会返回错误，这里忽略非致命错误。
			if !strings.Contains(err.Error(), "550") {
				continue
			}
			continue
		}
	}
	return nil
}

func (f *FTP) Put(_ context.Context, p string, r io.Reader, _ int64, _ string) error {
	full, err := f.cleanPath(p)
	if err != nil {
		return err
	}
	conn, err := f.dial()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Quit() }()
	if err := f.ensureDirs(conn, path.Dir(full)); err != nil {
		return err
	}
	return conn.Stor(full, r)
}

func (f *FTP) Get(_ context.Context, p string) (io.ReadCloser, error) {
	full, err := f.cleanPath(p)
	if err != nil {
		return nil, err
	}
	conn, err := f.dial()
	if err != nil {
		return nil, err
	}
	resp, err := conn.Retr(full)
	if err != nil {
		_ = conn.Quit()
		return nil, err
	}
	// 包装读取器，读完后关闭 FTP 连接。
	return &ftpReadCloser{resp: resp, conn: conn}, nil
}

func (f *FTP) Delete(_ context.Context, p string) error {
	full, err := f.cleanPath(p)
	if err != nil {
		return err
	}
	conn, err := f.dial()
	if err != nil {
		return err
	}
	defer func() { _ = conn.Quit() }()
	return conn.Delete(full)
}

func (f *FTP) URL(_ context.Context, p string, _ time.Duration) (string, error) {
	if f.publicURL == "" {
		return "", errors.New("FTP 存储需配置公网访问地址（PublicBaseURL）才能生成访问链接")
	}
	return f.publicURL + "/" + strings.TrimPrefix(p, "/"), nil
}

type ftpReadCloser struct {
	resp *ftp.Response
	conn *ftp.ServerConn
}

func (r *ftpReadCloser) Read(p []byte) (int, error) { return r.resp.Read(p) }

func (r *ftpReadCloser) Close() error {
	err := r.resp.Close()
	if qerr := r.conn.Quit(); err == nil {
		err = qerr
	}
	return err
}
