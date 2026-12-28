package dd

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"
)

// rebootedHub behaves like the real hub around a reboot: sessions opened while
// booting are accepted and can be polled without error, but their RPCs are
// never answered. Sessions opened afterwards work.
type rebootedHub struct {
	mu       sync.Mutex
	booting  bool
	sessions int
	dud      map[string]bool
}

func (h *rebootedHub) setBooting(b bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.booting = b
}

func (h *rebootedHub) start(t *testing.T) *Conn {
	t.Helper()
	old := rpcTimeout
	rpcTimeout = 600 * time.Millisecond
	t.Cleanup(func() { rpcTimeout = old })

	l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(DefaultPort))
	if err != nil {
		t.Skipf("port %d unavailable: %v", DefaultPort, err)
	}
	h.dud = make(map[string]bool)
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req genericRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		h.mu.Lock()
		defer h.mu.Unlock()

		if r.URL.Path == "/app/connect" {
			h.sessions++
			id := "s" + strconv.Itoa(h.sessions)
			h.dud[id] = h.booting
			const ts = 12345
			c, err := NewEncCipher(testKey, ts)
			if err != nil {
				t.Errorf("NewEncCipher: %v", err)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"sessionId": id, "sessionSecret": "session", "isEncrypted": true, "time": ts,
				"data": base64.StdEncoding.EncodeToString(c.Encrypt([]byte(`{"userAccess":{"nextAccess":1}}`))),
			})
			return
		}
		messages := []*Message{}
		if r.URL.Path != "/app/res/messages" && !h.dud[req.SessionID] {
			messages = append(messages, encryptedMessage(t, testKey, req.ProcessID, `{"code":0}`))
		}
		raw, _ := json.Marshal(messages)
		_ = json.NewEncoder(w).Encode(map[string]interface{}{"messages": string(raw)})
	}))
	srv.Listener.Close()
	srv.Listener = l
	srv.StartTLS()
	t.Cleanup(srv.Close)
	return &Conn{Host: "127.0.0.1"}
}

func mustConnect(t *testing.T, dc *Conn) {
	t.Helper()
	if err := dc.Connect(Credential{PhoneSecret: "secret"}); err != nil {
		t.Fatalf("Connect() error = %v", err)
	}
}

var fetch = RPC{Path: "/app/res/devices/fetch"}

func TestDudSession_DetectedAndReplaced(t *testing.T) {
	hub := &rebootedHub{booting: true}
	dc := hub.start(t)
	mustConnect(t, dc)

	for i := 1; i <= MaxRPCTimeouts; i++ {
		if _, err := dc.Messages(); err != nil {
			t.Fatalf("Messages() before timeout %d: %v, want no error yet", i, err)
		}
		if err := dc.RPC(fetch); !errors.Is(err, ErrTimeout) {
			t.Fatalf("RPC() %d error = %v, want ErrTimeout", i, err)
		}
	}
	if _, err := dc.Messages(); !errors.Is(err, ErrSessionDead) {
		t.Fatalf("Messages() error = %v, want ErrSessionDead", err)
	}

	hub.setBooting(false)
	mustConnect(t, dc)
	if err := dc.RPC(fetch); err != nil {
		t.Fatalf("RPC() on the new session: %v", err)
	}
	if _, err := dc.Messages(); err != nil {
		t.Fatalf("Messages() on the new session: %v", err)
	}
}

func TestSessionHealth(t *testing.T) {
	dc := &Conn{}
	dc.noteRPC(0, false)
	dc.noteRPC(0, true) // an answer resets the count
	dc.noteRPC(0, false)
	if dc.sessionDead() {
		t.Fatal("session dead after timeouts that weren't consecutive")
	}

	dc.sessionGen, dc.rpcTimeouts = 1, 0
	for i := 0; i < MaxRPCTimeouts+1; i++ {
		dc.noteRPC(0, false) // late timeouts from the previous session
	}
	if dc.sessionDead() {
		t.Fatal("timeouts from an old session killed the new one")
	}
}
