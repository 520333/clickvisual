package ai

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maskedPassword is what url.Redacted puts in place of a password
const maskedPassword = "xxxxx"

// newHTTPClient sends requests through proxyURL when it is set
func newHTTPClient(proxyURL string, timeoutSeconds int) (*http.Client, error) {
	client := &http.Client{Timeout: time.Duration(timeoutSeconds) * time.Second}
	if strings.TrimSpace(proxyURL) == "" {
		return client, nil
	}
	proxy, err := parseProxyURL(proxyURL)
	if err != nil {
		return nil, err
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxy)
	transport.DisableKeepAlives = true // the client is used once, do not leave idle connections behind
	client.Transport = transport
	return client, nil
}

func parseProxyURL(value string) (*url.URL, error) {
	// the parse error is not returned, it would contain the password
	u, err := url.Parse(strings.TrimSpace(value))
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5") {
		return nil, errors.New("代理地址格式不正确，应类似 http://主机:端口 或 socks5://主机:端口；密码里的特殊字符需要做 URL 编码")
	}
	return u, nil
}

// mergeProxyURL validates a submitted address and puts the saved password back when it is still masked
func mergeProxyURL(submitted, current string) (string, error) {
	if strings.TrimSpace(submitted) == "" {
		return "", nil
	}
	u, err := parseProxyURL(submitted)
	if err != nil {
		return "", err
	}
	if password, _ := u.User.Password(); password == maskedPassword {
		old, errOld := parseProxyURL(current)
		if errOld != nil || old.User.Username() != u.User.Username() {
			return "", errors.New("请重新填写代理密码")
		}
		u.User = old.User
	}
	return u.String(), nil
}

func maskProxyURL(value string) string {
	if value == "" {
		return ""
	}
	u, err := parseProxyURL(value)
	if err != nil {
		return ""
	}
	return u.Redacted()
}
