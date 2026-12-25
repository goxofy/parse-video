package parser

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
)

func TestPublicAddress(t *testing.T) {
	for _, host := range []string{
		"0.0.0.0", "10.0.0.1", "100.64.0.1", "127.0.0.1", "169.254.169.254", "172.16.0.1",
		"192.168.0.1", "198.18.0.1", "224.0.0.1", "240.0.0.1", "::1", "::ffff:127.0.0.1",
		"64:ff9b::a00:1", "2002:a00:1::", "fc00::1", "fe80::1", "3fff::1",
	} {
		if publicAddress(netip.MustParseAddr(host)) {
			t.Errorf("allowed special-purpose address %s", host)
		}
	}
	for _, host := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if !publicAddress(netip.MustParseAddr(host)) {
			t.Errorf("rejected public address %s", host)
		}
	}
}

func TestBilibiliShortLinkRedirects(t *testing.T) {
	var loopHits atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loop" {
			loopHits.Add(1)
			http.Redirect(w, r, "/loop", http.StatusFound)
			return
		}
		http.Redirect(w, r, "http://www.bilibili.com/video/BV1xx411c7mD", http.StatusFound)
	}))
	t.Cleanup(proxy.Close)
	t.Cleanup(resetProxy)
	if err := InitProxy(proxy.URL); err != nil {
		t.Fatal(err)
	}
	if id, err := (biliBili{}).getVideoIDFromURL(context.Background(), "http://b23.tv/share"); id != "BV1xx411c7mD" || err != nil {
		t.Fatalf("unexpected short-link result %q, %v", id, err)
	}
	if _, err := (biliBili{}).getVideoIDFromURL(context.Background(), "http://b23.tv/loop"); err == nil || loopHits.Load() != maxRedirects {
		t.Fatalf("loop got %d requests, error %v", loopHits.Load(), err)
	}
}

func TestRedirectStripsCredentialsAcrossHosts(t *testing.T) {
	var stripped atomic.Bool
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host == "www.bilibili.com" {
			http.Redirect(w, r, "http://mobile.www.bilibili.com/final", http.StatusFound)
			return
		}
		stripped.Store(r.Header.Get("Cookie") == "" && r.Header.Get("Authorization") == "" && r.Referer() == "")
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(proxy.Close)
	t.Cleanup(resetProxy)
	if err := InitProxy(proxy.URL); err != nil {
		t.Fatal(err)
	}
	_, err := newClient(SourceBiliBili).R().
		SetHeader("Cookie", "test=placeholder").
		SetHeader("Authorization", "Bearer placeholder").
		Get("http://www.bilibili.com/video")
	if err != nil || !stripped.Load() {
		t.Fatalf("credentials were not stripped on redirect, error %v", err)
	}
}

func TestRedirectStripsRefererOnReturnToInitialHost(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "http://mobile.www.bilibili.com/intermediate?token=placeholder", http.StatusFound)
		case "/intermediate":
			http.Redirect(w, r, "http://www.bilibili.com/final", http.StatusFound)
		case "/final":
			if r.Referer() != "" {
				t.Error("cross-host Referer survived the redirect back to the initial host")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(proxy.Close)
	t.Cleanup(resetProxy)
	if err := InitProxy(proxy.URL); err != nil {
		t.Fatal(err)
	}
	response, err := newClient(SourceBiliBili).R().Get("http://www.bilibili.com/start")
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode() != http.StatusNoContent {
		t.Fatalf("expected to reach the final URL, got HTTP %d", response.StatusCode())
	}
}

func TestPublicDialContext(t *testing.T) {
	public := netip.MustParseAddr("8.8.8.8")
	private := netip.MustParseAddr("::ffff:127.0.0.1")
	for _, test := range []struct {
		name      string
		addresses []netip.Addr
		wantDial  bool
	}{
		{"pins the resolved public address", []netip.Addr{public}, true},
		{"rejects mixed public and private answers", []netip.Addr{public, private}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			dialed := false
			dialErr := errors.New("test dial failure")
			dial := publicDialContext(
				func(_ context.Context, network, host string) ([]netip.Addr, error) {
					if network != "ip" || host != "www.bilibili.com" {
						t.Fatalf("unexpected lookup %s %s", network, host)
					}
					return test.addresses, nil
				},
				func(_ context.Context, network, address string) (net.Conn, error) {
					dialed = true
					if network != "tcp" || address != "8.8.8.8:443" {
						t.Fatalf("dialed %s %s instead of the validated IP", network, address)
					}
					return nil, dialErr
				},
			)
			_, err := dial(context.Background(), "tcp", "www.bilibili.com:443")
			if err == nil || dialed != test.wantDial || errors.Is(err, dialErr) != test.wantDial {
				t.Fatalf("dialed %v, got error %v", dialed, err)
			}
		})
	}
}
