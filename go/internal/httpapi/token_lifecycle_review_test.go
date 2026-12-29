package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/quests-inc/quests/go/internal/identity"
	"github.com/quests-inc/quests/go/internal/platform/events"
)

func TestReviewTokenRevocationIndependentOfDisplayName(t *testing.T) {
	for _, name := range []string{"integration", "internal"} {
		t.Run(name, func(t *testing.T) {
			s := newAttachmentServer(t, "", "", 0)
			s.Auth, s.AuthRequired = s.Store.Identity, true
			u, err := s.Auth.CreateUser("reviewuser", "test-password")
			if err != nil {
				t.Fatal(err)
			}
			ws, err := s.Auth.CreateWorkspace(t.Context(), u.ID, "Review")
			if err != nil {
				t.Fatal(err)
			}
			token, err := s.Auth.CreateAPIToken(u.ID, name, ws.ID)
			if err != nil {
				t.Fatal(err)
			}
			srv := httptest.NewServer(s.Handler())
			defer srv.Close()
			headers := http.Header{"Authorization": {"Bearer " + token}, WorkspaceHeader: {fmt.Sprint(ws.ID)}}
			conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http")+"/ws", headers)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatal(err)
			}
			if _, _, err = conn.ReadMessage(); err != nil {
				t.Fatal(err)
			}
			list, err := s.Auth.ListUserTokens(u.ID, ws.ID)
			if err != nil || len(list) != 1 {
				t.Fatalf("token list: count=%d err=%v", len(list), err)
			}
			if err = s.Auth.RevokeUserToken(u.ID, list[0].ID); err != nil {
				t.Fatal(err)
			}
			w := doJSON(t, s.Handler(), "GET", "/api/events", nil, map[string]string{"Authorization": "Bearer " + token, WorkspaceHeader: fmt.Sprint(ws.ID)})
			if w.Code != http.StatusUnauthorized {
				t.Fatalf("revoked HTTP token status=%d", w.Code)
			}
			s.Hub.Publish("quest_updated", events.PublishOpts{Workspace: ws.ID, Title: "test event"})
			if _, _, err = conn.ReadMessage(); err == nil {
				t.Fatal("revoked token still receives an event on its existing connection")
			}
		})
	}
}

func TestReviewWorkspaceMembershipChangesApplyToSessionAndToken(t *testing.T) {
	s := newAttachmentServer(t, "", "", 0)
	s.Auth, s.AuthRequired = s.Store.Identity, true
	owner, err := s.Auth.CreateUser("owner", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	member, err := s.Auth.CreateUser("member", "test-password")
	if err != nil {
		t.Fatal(err)
	}
	shared, err := s.Auth.CreateWorkspace(t.Context(), owner.ID, "Shared")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Auth.CreateWorkspace(t.Context(), owner.ID, "Other")
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Auth.AddWorkspaceMember(t.Context(), shared.ID, member.ID, identity.RoleMember); err != nil {
		t.Fatal(err)
	}
	session, _, err := s.Auth.CreateSession(member.ID, "test")
	if err != nil {
		t.Fatal(err)
	}
	token, err := s.Auth.CreateAPIToken(member.ID, "test", shared.ID)
	if err != nil {
		t.Fatal(err)
	}
	h := s.Handler()
	credentials := []map[string]string{
		{"Cookie": SessionCookie + "=" + session},
		{"Authorization": "Bearer " + token},
	}
	for i, headers := range credentials {
		headers[WorkspaceHeader] = fmt.Sprint(shared.ID)
		if w := doJSON(t, h, "GET", "/api/notes", nil, headers); w.Code != 200 {
			t.Fatalf("member read %d: status=%d", i, w.Code)
		}
		if w := doJSON(t, h, "PATCH", fmt.Sprintf("/api/workspaces/%d", shared.ID), map[string]any{"name": "Changed"}, headers); w.Code != 403 {
			t.Fatalf("member rename %d: status=%d", i, w.Code)
		}
		headers[WorkspaceHeader] = fmt.Sprint(other.ID)
		if w := doJSON(t, h, "GET", "/api/notes", nil, headers); w.Code != 403 {
			t.Fatalf("non-member read %d: status=%d", i, w.Code)
		}
	}
	if err = s.Auth.RemoveWorkspaceMember(t.Context(), shared.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	for i, headers := range credentials {
		headers[WorkspaceHeader] = fmt.Sprint(shared.ID)
		if w := doJSON(t, h, "GET", "/api/notes", nil, headers); w.Code != 403 {
			t.Fatalf("removed member read %d: status=%d", i, w.Code)
		}
	}
}
