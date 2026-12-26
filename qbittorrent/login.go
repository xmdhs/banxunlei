package qbittorrent

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"

	"github.com/samber/lo"
)

type Qbit struct {
	root string
	c    http.Client
}

type ErrStatusNotOk int

func (e ErrStatusNotOk) Error() string {
	return fmt.Sprintf("status %d", int(e))
}

func Login(ctx context.Context, root string, c http.Client, username, password string) (*Qbit, error) {
	c.Jar = lo.Must(cookiejar.New(nil))

	q := Qbit{
		c:    c,
		root: root,
	}

	v := url.Values{}
	v.Set("username", username)
	v.Set("password", password)

	endpoint, err := url.JoinPath(q.root, "/api/v2/auth/login")
	if err != nil {
		return nil, fmt.Errorf("Login: %w", err)
	}
	reqs, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(v.Encode()))
	if err != nil {
		return nil, fmt.Errorf("Login: %w", err)
	}
	reqs.Header.Add("content-type", "application/x-www-form-urlencoded; charset=UTF-8")
	rep, err := c.Do(reqs)
	if err != nil {
		return nil, fmt.Errorf("Login: %w", err)
	}
	defer rep.Body.Close()

	if rep.StatusCode != 200 {
		return nil, fmt.Errorf("Login: %w", ErrStatusNotOk(rep.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(rep.Body, 64))
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(body)) != "Ok." {
		return nil, fmt.Errorf("qBittorrent 登录失败，请检查凭据和地址")
	}
	return &q, nil
}
