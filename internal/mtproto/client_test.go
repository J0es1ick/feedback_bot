package mtproto

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"feedbackbot/internal/feedback"
	"feedbackbot/internal/proxy"
)

// Scripted TDLib JSON transport deliberately delivers final status before the RPC reply.
type fakeWire struct {
	q       [][]byte
	methods []string
	fail    bool
}

func (f *fakeWire) push(e object) { b, _ := json.Marshal(e); f.q = append(f.q, b) }
func (f *fakeWire) Receive() []byte {
	if len(f.q) == 0 {
		return nil
	}
	b := f.q[0]
	f.q = f.q[1:]
	return b
}
func (f *fakeWire) Close() {}
func (f *fakeWire) Send(b []byte) {
	var call object
	_ = json.Unmarshal(b, &call)
	name := call["@type"].(string)
	f.methods = append(f.methods, name)
	rsp := object{"@type": "ok", "@extra": call["@extra"]}
	switch name {
	case "setNetworkType":
		if call["type"].(map[string]any)["@type"] == "networkTypeOther" {
			f.push(object{"@type": "updateConnectionState", "state": object{"@type": "connectionStateReady"}})
		}
	case "addProxy":
		rsp["@type"] = "addedProxy"
	case "setTdlibParameters":
		f.push(object{"@type": "updateAuthorizationState", "authorization_state": object{"@type": "authorizationStateWaitPhoneNumber"}})
	case "checkAuthenticationBotToken":
		f.push(object{"@type": "updateAuthorizationState", "authorization_state": object{"@type": "authorizationStateReady"}})
	case "getMe":
		rsp["@type"] = "user"
		rsp["type"] = object{"@type": "userTypeBot"}
		rsp["usernames"] = object{"active_usernames": []string{"example_bot"}}
	case "forwardMessages":
		id := call["chat_id"]
		m := object{"id": -5, "chat_id": id, "sending_state": object{"@type": "messageSendingStatePending"}}
		rsp["@type"] = "messages"
		rsp["messages"] = []object{m}
		update := object{"@type": "updateMessageSendSucceeded", "message": object{"id": 20, "chat_id": id}, "old_message_id": -5}
		if f.fail {
			update["@type"] = "updateMessageSendFailed"
			update["error"] = object{"@type": "error", "code": 403, "message": "forbidden"}
		}
		f.push(update)
	}
	f.push(rsp)
}
func TestProxyBeforeBotAuthAndConfirmedForward(t *testing.T) {
	f := new(fakeWire)
	f.push(object{"@type": "updateAuthorizationState", "authorization_state": object{"@type": "authorizationStateWaitTdlibParameters"}})
	c := &Client{w: f}
	name, err := c.login(context.Background(), proxy.Route{Kind: "mtproto", Address: "127.0.0.1:443", Secret: "test"}, "123:test", Credentials{ID: 42, Hash: "test"}, t.TempDir())
	if err != nil || name != "example_bot" {
		t.Fatalf("login: %v", err)
	}
	if f.methods[0] != "getAuthorizationState" || f.methods[1] != "setNetworkType" || f.methods[2] != "addProxy" || f.methods[3] != "setTdlibParameters" {
		t.Fatal(f.methods)
	}
	m := feedback.Message{ChatID: 22, MessageID: 1048576, Action: feedback.Submit}
	if err = c.Forward(context.Background(), 11, m); err != nil {
		t.Fatal(err)
	}
	f.fail = true
	if err = c.Forward(context.Background(), 11, m); !errors.Is(err, feedback.ErrUnavailable) {
		t.Fatalf("expected definitive failure, got %v", err)
	}
}
