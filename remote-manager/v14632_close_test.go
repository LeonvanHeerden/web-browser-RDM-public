package main

import (
	"errors"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// A browser that has sent something WRM did not read yet still hears why its terminal ended. A
// connection closed over unread data is reset, and the reason was lost with it.
func TestV14632TheBrowserHearsWhyItEnded(t *testing.T) {
	srv := newTestServer(t)
	u := newTestUser(t, srv, "close-632", false)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() { // a server that answers late and then hangs up
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			time.AfterFunc(300*time.Millisecond, func() { c.Close() })
		}
	}()
	id := u.addConnection("late", ln.Addr().String())
	header := http.Header{"Origin": {srv.URL}, "Cookie": {u.cookie.Name + "=" + u.cookie.Value}}
	for i := 0; i < 5; i++ {
		ws, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws/ssh?id="+strconv.Itoa(id)+"&cols=80&rows=24", header)
		if err != nil {
			t.Fatal(err)
		}
		sent := make(chan error, 1)
		go func() { // the page goes on sending until it is told to stop
			for {
				if err := ws.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":81,"rows":24}`)); err != nil {
					sent <- err
					return
				}
				time.Sleep(5 * time.Millisecond)
			}
		}()
		var text strings.Builder
		for {
			_, msg, err := ws.ReadMessage()
			if err == nil {
				text.Write(msg)
				continue
			}
			var ce *websocket.CloseError
			if !errors.As(err, &ce) || ce.Code != wsCloseConnectFailed || !strings.Contains(text.String(), "Connection failed") {
				t.Errorf("the browser hears %v after %q", err, text.String())
			}
			break
		}
		if err := <-sent; !errors.Is(err, websocket.ErrCloseSent) {
			t.Errorf("the connection was cut while the browser was sending: %v", err)
		}
		ws.Close()
	}
}
