package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"

	"github.com/almightie0214/igor-theora/core/lang"
	"github.com/almightie0214/igor-theora/internal/theora"
	"github.com/skip2/go-qrcode"
	"golang.org/x/sys/windows"
)

func (d *desktop) phone() {
	w, session := d.window, d.session
	go func() {
		image, err := phoneCode(d.app.Context(), session)
		d.post(func() {
			if d.window != w {
				return
			}
			result := map[string]string{"image": image}
			if err != nil {
				result["error"] = d.language().Error(err)
			}
			data, _ := json.Marshal(result)
			d.script(fmt.Sprintf("dispatchEvent(new CustomEvent('theora-phone',{detail:%s}))", data))
		})
	}()
}

func tailscale(ctx context.Context, dst any, args ...string) error {
	cmd := exec.CommandContext(ctx, "tailscale", args...)
	cmd.SysProcAttr = &windows.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	data, err := cmd.Output()
	if errors.Is(err, exec.ErrNotFound) {
		return lang.Errorf("이 PC에서 Tailscale을 찾지 못해 폰으로 접속할 수 없습니다. Tailscale을 설치하고 로그인하세요.")
	}
	if err != nil {
		return lang.Errorf("Tailscale %s 실행 실패 · %w · 설치와 로그인 상태를 확인하세요", strings.Join(args, " "), err)
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return lang.Errorf("Tailscale 응답을 읽을 수 없습니다 · %w", err)
	}
	return nil
}

// phoneName is what the phone calls this computer.
func phoneName(ctx context.Context) (string, error) {
	var status struct{ Self struct{ DNSName string } }
	err := tailscale(ctx, &status, "status", "--json")
	return strings.ToLower(strings.TrimSuffix(status.Self.DNSName, ".")), err
}

func phoneCode(ctx context.Context, session *theora.DesktopSession) (string, error) {
	name, err := phoneName(ctx)
	if err != nil {
		return "", err
	}
	if !strings.HasSuffix(name, ".ts.net") || strings.ContainsAny(name, "/@:?#\\") {
		return "", lang.Errorf("Tailscale에서 이 PC의 이름을 찾을 수 없습니다")
	}
	var serve struct {
		Web map[string]struct {
			Handlers map[string]struct{ Proxy string }
		}
		TCP         map[string]struct{ HTTPS bool }
		AllowFunnel map[string]bool
	}
	if err := tailscale(ctx, &serve, "serve", "status", "--json"); err != nil {
		return "", err
	}
	key := name + ":443"
	dest, _ := url.Parse(session.Origin())
	proxy, err := url.Parse(serve.Web[key].Handlers["/"].Proxy)
	if err != nil || proxy.Scheme != "http" || proxy.Host != dest.Host || strings.Trim(proxy.Path, "/") != "" || serve.AllowFunnel[key] || !serve.TCP["443"].HTTPS {
		return "", lang.Errorf("Tailscale Serve에서 https://%s/ 를 http://%s 로 연결하세요. 공개 연결은 사용할 수 없습니다.", name, dest.Host)
	}
	login, err := session.Login()
	if err != nil {
		return "", err
	}
	dest, _ = url.Parse(login)
	dest.Scheme, dest.Host = "https", name
	data, err := qrcode.Encode(dest.String(), qrcode.Medium, 320)
	if err != nil {
		return "", err
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(data), nil
}
