package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/sugetek/cot/internal/proto"
)

// The tool to follow the session's pull requests. cotd does it, and answers as
// it does for the memory (memtool.go).

const followPullRequest = "follow_pull_request"

// followWait is how long a call waits: cotd looks at each repository and asks
// GitHub first.
var followWait = 90 * time.Second

const followInstructions = `Cot can follow a pull request of this session: when its checks fail, Cot sends you a message here, so that you can fix them. Turn that on or off with follow_pull_request when the user asks you to follow, watch, keep an eye on or keep fixing a pull request, or to stop. Do not wait for checks or poll them yourself.`

var followTools = []map[string]any{{
	"name": followPullRequest,
	"description": "Follow a pull request of this session, or stop. While Cot follows it, you get a message when the checks of a new commit have failed, also after this session was paused. " +
		"It ends when the pull request is merged or closed, or after 5 failed attempts in a row. It does not react to reviews, comments or merge conflicts. " +
		"It uses the user's plan: call this only when the user asked for it, and after the pull request is open.",
	"inputSchema": obj(nil, map[string]any{
		"follow": map[string]any{"type": "boolean", "description": "true (the default) to follow it, false to stop."},
		"number": map[string]any{"type": "integer", "description": "The pull request's number. Leave it out if the session has only one."},
		"repo":   textArg("Its repository, such as owner/name, if the number alone is not clear."),
	}),
	"annotations": map[string]any{"readOnlyHint": false, "destructiveHint": false, "openWorldHint": false},
}}

func followCall(args json.RawMessage) (proto.FollowRequest, error) {
	a := struct {
		Follow *bool  `json:"follow"`
		Number int    `json:"number"`
		Repo   string `json:"repo"`
	}{}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return proto.FollowRequest{}, fmt.Errorf("invalid arguments: %v", err)
		}
	}
	return proto.FollowRequest{On: a.Follow == nil || *a.Follow, Number: a.Number, Repo: a.Repo}, nil
}

// Follow passes a call to cotd and returns its answer.
func (s *Session) Follow(ctx context.Context, req proto.FollowRequest) (string, error) {
	gone := errors.New("this session cannot follow pull requests")
	s.mu.Lock()
	ok := s.follow
	s.mu.Unlock()
	if !ok {
		return "", gone
	}
	return s.callCot(ctx, followWait, gone, "It may still be done: calling this again does no harm", func(id string) (string, any) {
		req.RequestID = id
		return proto.KindFollowRequest, req
	})
}
