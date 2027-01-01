package main

import (
	"netpala/common"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// agentModel is a model with nothing in front of the screen, ready to be asked
// for a secret. The agent itself is nil, which every call site tolerates --
// registration can fail and netpala still runs.
func agentModel() NetpalaData {
	return safeListener(linkModel(false, nil))
}

func secretRequest() common.SecretRequestMsg {
	return common.SecretRequestMsg{
		ID:       "/org/freedesktop/NetworkManager/Settings/3/802-11-wireless-security",
		SSID:     "nikolatesla2",
		Setting:  "802-11-wireless-security",
		Retrying: true,
	}
}

// NetworkManager asking is not something the user pressed, so the prompt has to
// open itself -- and say which network it is asking about, since the user may
// have done nothing to provoke it.
func TestASecretRequestOpensThePrompt(t *testing.T) {
	next, _ := agentModel().Update(secretRequest())
	got := next.(NetpalaData)

	if got.PopupState != 2 {
		t.Fatalf("PopupState = %d, want the password popup", got.PopupState)
	}
	if got.PasswordForm.RequestID != secretRequest().ID {
		t.Errorf("RequestID = %q, want the request being answered", got.PasswordForm.RequestID)
	}
	if got.PasswordForm.SSID != "nikolatesla2" {
		t.Errorf("SSID = %q, want the network NetworkManager named", got.PasswordForm.SSID)
	}
	if got.PasswordForm.Message == "" {
		t.Error("the prompt says nothing about why it opened")
	}
}

// Answering sends the secret to the agent and nothing else. The activation is
// already in flight inside NetworkManager, which saves the key itself if the
// connection comes up, so there is nothing here to write.
func TestAnsweringThePromptClosesItCleanly(t *testing.T) {
	next, _ := agentModel().Update(secretRequest())
	answered, _ := next.(NetpalaData).Update(common.SubmitAgentSecretMsg{
		ID: secretRequest().ID, Value: "hunter2",
	})
	got := answered.(NetpalaData)

	if got.PopupState != -1 {
		t.Errorf("PopupState = %d, want the popup closed", got.PopupState)
	}
	if got.PasswordForm.RequestID != "" {
		t.Error("the popup still holds a request id; the next prompt would answer the wrong call")
	}
}

// Escape has to answer too. NetworkManager is blocked on the call, so a prompt
// that closed without saying no would leave the activation hanging behind it
// until the request times out.
func TestCancellingThePromptStillAnswers(t *testing.T) {
	next, _ := agentModel().Update(secretRequest())
	withPrompt := next.(NetpalaData)

	if withPrompt.PasswordForm.RequestID == "" {
		t.Fatal("no request to cancel")
	}

	closed, _ := withPrompt.Update(common.ExitFormMsg{})
	got := closed.(NetpalaData)

	if got.PopupState != -1 {
		t.Errorf("PopupState = %d, want the popup closed", got.PopupState)
	}
	if got.PasswordForm.RequestID != "" {
		t.Error("the popup still holds a request id after being cancelled")
	}
}

// Taking the screen away from whatever is in front of it, to ask about an
// activation the user may know nothing about, is worse than declining. The
// EapProfileMsg path reasons the same way.
func TestASecretRequestDoesNotStealAnOpenPopup(t *testing.T) {
	m := agentModel()
	m.PopupState = 1 // a confirmation is up

	next, _ := m.Update(secretRequest())
	got := next.(NetpalaData)

	if got.PopupState != 1 {
		t.Errorf("PopupState = %d, want the confirmation left alone", got.PopupState)
	}
	if got.PasswordForm.RequestID != "" {
		t.Error("the password popup was loaded behind the confirmation")
	}
}

// A timeout withdraws the prompt, or the user answers into a call that is gone.
func TestATimedOutRequestTakesThePromptDown(t *testing.T) {
	next, _ := agentModel().Update(secretRequest())
	out, cmd := next.(NetpalaData).Update(common.SecretRequestTimedOutMsg{ID: secretRequest().ID})
	got := out.(NetpalaData)

	if got.PopupState != -1 {
		t.Errorf("PopupState = %d, want the popup closed", got.PopupState)
	}
	if cmd == nil {
		t.Error("the user was not told the request was declined")
	}
}

// A timeout for some other request must not close the prompt that is up.
func TestATimeoutForAnotherRequestIsIgnored(t *testing.T) {
	next, _ := agentModel().Update(secretRequest())
	out, _ := next.(NetpalaData).Update(common.SecretRequestTimedOutMsg{ID: "some/other/request"})
	got := out.(NetpalaData)

	if got.PopupState != 2 {
		t.Errorf("PopupState = %d, want the prompt still up", got.PopupState)
	}
}

// The popup serves three questions now and the answer goes somewhere different
// in each. Enter on an agent request must produce the agent's message and not
// one that would join a network or rewrite a profile.
func TestThePromptAnswersTheAgentAndNotTheJoinPath(t *testing.T) {
	next, _ := agentModel().Update(secretRequest())
	m := next.(NetpalaData)

	// Move the selection onto Connect, then press it.
	withFocus, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	submitted, cmd := withFocus.(NetpalaData).Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = submitted
	if cmd == nil {
		t.Fatal("pressing Connect produced nothing")
	}

	switch msg := cmd().(type) {
	case common.SubmitAgentSecretMsg:
		if msg.ID != secretRequest().ID {
			t.Errorf("answered %q, want %q", msg.ID, secretRequest().ID)
		}
	case common.SubmitPasswordMsg:
		t.Error("the prompt answered the join path; NetworkManager is still waiting")
	case common.SubmitSecretEditMsg:
		t.Error("the prompt tried to rewrite a profile instead of answering")
	default:
		t.Errorf("pressing Connect produced %T", msg)
	}
}

// The wording is the point. NetworkManager sets REQUEST_NEW after an
// association timeout as readily as after a rejection, so the saved key is very
// often the right one -- telling the user it is wrong sends them off to look up
// something that was never the problem.
func TestTheRetryPromptDoesNotBlameThePassword(t *testing.T) {
	retry := common.SecretRequestPrompt(true)

	if retry == "" {
		t.Fatal("a retry says nothing at all")
	}
	for _, forbidden := range []string{"wrong", "incorrect", "invalid", "bad password"} {
		if strings.Contains(strings.ToLower(retry), forbidden) {
			t.Errorf("%q says the password is %s; it is not known to be", retry, forbidden)
		}
	}
	if !strings.Contains(strings.ToLower(retry), "may still be right") {
		t.Errorf("%q does not say the saved key may be fine", retry)
	}
	if retry == common.SecretRequestPrompt(false) {
		t.Error("a retry and a first ask read the same")
	}
}
