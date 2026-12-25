package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/agy"
	"github.com/Rogue324/AntigravityOnFnOs/backend/internal/session"
)

func TestSessionArchiveFlowAndIsolation(t *testing.T) {
	srv, ts, cookie := setupUserTestServer(t, true)
	srv.chatRunner = func(_ context.Context, _ agy.ChatRequest, emit func(agy.ChatEvent)) (*agy.ChatResult, error) {
		emit(agy.ChatEvent{Type: "text", Delta: "已恢复"})
		return &agy.ChatResult{
			Message: session.Message{Role: "assistant", Content: "已恢复"},
		}, nil
	}

	s1 := createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "Bob-1")
	time.Sleep(5 * time.Millisecond)
	s2 := createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "Bob-2")
	_ = createSessionAsUser(t, ts.URL, cookie, "1002", "carol", "false", "Carol-1")

	origUpdated := s1.UpdatedAt

	// Cross-user archive must return 404.
	resp := doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+s1.ID, cookie, "1002", "carol", "false", `{"archived":true}`)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user archive expected 404, got %d", resp.StatusCode)
	}

	// Archive s1 preserves UpdatedAt.
	resp = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+s1.ID, cookie, "1001", "bob", "false", `{"archived":true}`)
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		t.Fatalf("archive s1 expected 200, got %d: %s", resp.StatusCode, string(b))
	}
	var archivedResp sessionDetailResponse
	_ = json.NewDecoder(resp.Body).Decode(&archivedResp)
	_ = resp.Body.Close()
	if !archivedResp.Archived || archivedResp.ArchivedAt == nil {
		t.Fatalf("expected archived=true with archived_at, got %+v", archivedResp.Session)
	}
	if !archivedResp.UpdatedAt.Equal(origUpdated) {
		t.Fatalf("expected UpdatedAt preserved (%v), got %v", origUpdated, archivedResp.UpdatedAt)
	}

	// Default list (active only) shows only s2 and archived_count=1 for Bob.
	fetchList := func(uid, name, query string) ([]session.Summary, int) {
		r := doUserReq(t, http.MethodGet, ts.URL+"/api/sessions"+query, cookie, uid, name, "false", "")
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/sessions%s expected 200, got %d", query, r.StatusCode)
		}
		var out struct {
			Sessions      []session.Summary `json:"sessions"`
			ArchivedCount int               `json:"archived_count"`
		}
		if err := json.NewDecoder(r.Body).Decode(&out); err != nil {
			t.Fatalf("decode list: %v", err)
		}
		return out.Sessions, out.ArchivedCount
	}

	activeBob, cntBob := fetchList("1001", "bob", "")
	if len(activeBob) != 1 || activeBob[0].ID != s2.ID || cntBob != 1 {
		t.Fatalf("unexpected activeBob: %+v count=%d", activeBob, cntBob)
	}
	archivedBob, cntBob2 := fetchList("1001", "bob", "?archived=true")
	if len(archivedBob) != 1 || archivedBob[0].ID != s1.ID || cntBob2 != 1 {
		t.Fatalf("unexpected archivedBob: %+v count=%d", archivedBob, cntBob2)
	}
	allBob, _ := fetchList("1001", "bob", "?archived=all")
	if len(allBob) != 2 {
		t.Fatalf("expected 2 total sessions for Bob, got %d", len(allBob))
	}
	// Carol's archived_count must remain isolated (0).
	_, cntCarol := fetchList("1002", "carol", "")
	if cntCarol != 0 {
		t.Fatalf("expected Carol archived_count=0, got %d", cntCarol)
	}

	// Sending a message to archived s1 automatically unarchives it.
	resp = doUserReq(t, http.MethodPost, ts.URL+"/api/sessions/"+s1.ID+"/chat", cookie, "1001", "bob", "false", `{"prompt":"继续聊聊"}`)
	_, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("chat on archived session expected 200, got %d", resp.StatusCode)
	}
	activeBob, cntBob = fetchList("1001", "bob", "")
	if len(activeBob) != 2 || cntBob != 0 {
		t.Fatalf("expected auto-unarchive after chat, active=%d count=%d", len(activeBob), cntBob)
	}
}

func TestSessionPinningSortAndArchiveClearsPin(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)
	s1 := createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "Old")
	time.Sleep(5 * time.Millisecond)
	s2 := createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "New")
	origUpdated := s1.UpdatedAt

	// Pin older session s1 -> must sort before s2 while preserving UpdatedAt.
	resp := doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+s1.ID, cookie, "1001", "bob", "false", `{"pinned":true}`)
	var pinned sessionDetailResponse
	_ = json.NewDecoder(resp.Body).Decode(&pinned)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !pinned.Pinned || !pinned.UpdatedAt.Equal(origUpdated) {
		t.Fatalf("unexpected pin response: code=%d sess=%+v", resp.StatusCode, pinned.Session)
	}
	list := listSessionsAsUser(t, ts.URL, cookie, "1001", "bob", "false")
	if len(list) != 2 || list[0].ID != s1.ID || list[1].ID != s2.ID {
		t.Fatalf("expected pinned s1 first, got %+v", list)
	}

	// Archiving s1 clears pinned flag.
	resp = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+s1.ID, cookie, "1001", "bob", "false", `{"archived":true}`)
	var archived sessionDetailResponse
	_ = json.NewDecoder(resp.Body).Decode(&archived)
	_ = resp.Body.Close()
	if !archived.Archived || archived.Pinned {
		t.Fatalf("expected archive to clear pinned, got %+v", archived.Session)
	}
}

func TestClearArchivedSessionsSafetyAndIsolation(t *testing.T) {
	_, ts, cookie := setupUserTestServer(t, true)
	bobActive := createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "Bob-Active")
	bobArch := createSessionAsUser(t, ts.URL, cookie, "1001", "bob", "false", "Bob-Arch")
	carolArch := createSessionAsUser(t, ts.URL, cookie, "1002", "carol", "false", "Carol-Arch")

	r := doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+bobArch.ID, cookie, "1001", "bob", "false", `{"archived":true}`)
	_ = r.Body.Close()
	r = doUserReq(t, http.MethodPatch, ts.URL+"/api/sessions/"+carolArch.ID, cookie, "1002", "carol", "false", `{"archived":true}`)
	_ = r.Body.Close()

	// Safety guard: missing ?archived=true must return 400.
	r = doUserReq(t, http.MethodDelete, ts.URL+"/api/sessions", cookie, "1001", "bob", "false", "")
	_ = r.Body.Close()
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 without archived=true, got %d", r.StatusCode)
	}

	// Bob clears his archived sessions -> deletes only bobArch.
	r = doUserReq(t, http.MethodDelete, ts.URL+"/api/sessions?archived=true", cookie, "1001", "bob", "false", "")
	var out struct {
		OK      bool `json:"ok"`
		Deleted int  `json:"deleted"`
	}
	_ = json.NewDecoder(r.Body).Decode(&out)
	_ = r.Body.Close()
	if r.StatusCode != http.StatusOK || !out.OK || out.Deleted != 1 {
		t.Fatalf("unexpected clear archived response: code=%d out=%+v", r.StatusCode, out)
	}

	// Bob's active session remains intact; Carol's archived session remains intact.
	bobList := listSessionsAsUser(t, ts.URL, cookie, "1001", "bob", "false")
	if len(bobList) != 1 || bobList[0].ID != bobActive.ID {
		t.Fatalf("expected bobActive intact, got %+v", bobList)
	}
	r = doUserReq(t, http.MethodGet, ts.URL+"/api/sessions?archived=true", cookie, "1002", "carol", "false", "")
	var carolResp struct {
		Sessions []session.Summary `json:"sessions"`
	}
	_ = json.NewDecoder(r.Body).Decode(&carolResp)
	_ = r.Body.Close()
	if len(carolResp.Sessions) != 1 || carolResp.Sessions[0].ID != carolArch.ID {
		t.Fatalf("expected carolArch intact, got %+v", carolResp.Sessions)
	}
}
