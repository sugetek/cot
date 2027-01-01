package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sugetek/cot/internal/proto"
	"github.com/sugetek/cot/internal/store"
)

// Files attached to messages. Images go to the model as such. Others are put
// on the session's machine, and the message says where: every agent reads
// files, in its own way and as much as it needs.

const maxFileBytes = 10 << 20

// Message is what a user sends.
type Message struct {
	Text   string        `json:"text"`
	Images []proto.Image `json:"images,omitempty"`
	Files  []NewFile     `json:"files,omitempty"`
}

func (m Message) empty() bool { return m.Text == "" && len(m.Images)+len(m.Files) == 0 }

// NewFile is an attached file that is not an image.
type NewFile struct {
	Name string `json:"name"`
	Data []byte `json:"data"` // base64 in JSON
}

// documents are the files with text in a format of their own. Keep in step
// with lib/attachments.ts.
var documents = map[string]bool{
	".pdf": true, ".doc": true, ".docx": true, ".xls": true, ".xlsx": true, ".ppt": true, ".pptx": true,
	".odt": true, ".ods": true, ".odp": true, ".epub": true,
}

// isText guesses as Git does: text has no zero bytes. UTF-16, which some
// programs export, has them but says so.
func isText(b []byte) bool {
	if bytes.HasPrefix(b, []byte{0xff, 0xfe}) || bytes.HasPrefix(b, []byte{0xfe, 0xff}) {
		return true
	}
	return !bytes.Contains(b[:min(len(b), 8000)], []byte{0})
}

func checkFile(name string, data []byte) error {
	switch {
	case len(data) == 0:
		return invalid("%s is empty", name)
	case len(data) > maxFileBytes:
		return invalid("%s is larger than %d MB", name, maxFileBytes>>20)
	case !documents[strings.ToLower(path.Ext(name))] && !isText(data):
		return invalid("%s cannot be attached: only images, text and documents can", name)
	}
	return nil
}

// fileName makes a name from a browser fit a folder and a line of text.
func fileName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, path.Base(strings.ReplaceAll(name, "\\", "/")))
	name = strings.TrimSpace(name)
	if strings.Trim(name, "./") == "" {
		return "file"
	}
	// File systems allow 255 bytes. The end says what it is.
	if ext := path.Ext(name); len(name) > 200 {
		if len(ext) > 20 {
			ext = ""
		}
		name = strings.ToValidUTF8(name[:200-len(ext)], "") + ext
	}
	return name
}

// sentFiles are the files in the part of the conversation that the agent of e
// has not seen, the newest ones up to what one message can have.
func (s *Service) sentFiles(ctx context.Context, e *store.Session) []store.Attachment {
	evs, err := s.Store.ListSessionEvents(ctx, e.ID, *e.BriefAfter, 0)
	if err != nil {
		return nil
	}
	var out []store.Attachment
	size := 0
	for _, ev := range slices.Backward(evs) {
		var m userMessage
		if ev.Kind != proto.KindUserMessage || json.Unmarshal(ev.Payload, &m) != nil {
			continue
		}
		for _, f := range m.Files {
			if size += f.Size; size > maxAttachedBytes {
				return out
			}
			out = append(out, f)
		}
	}
	return out
}

// filesTag opens the list of files that goes after a message.
const filesTag = "<cot-files>"

// giveFiles puts files on the session's machine and returns the words that
// tell the agent. earlier are those of messages before this one.
func (s *Service) giveFiles(ctx context.Context, x *store.Sandbox, e *store.Session, files, earlier []store.Attachment) (string, error) {
	put := func(files []store.Attachment) (string, error) {
		list := ""
		for _, f := range files {
			a, err := s.Store.GetAttachment(ctx, e.ID, f.ID)
			if err != nil {
				return "", err
			}
			var res proto.FileRes
			if err := s.agentDo(ctx, x, "POST", "/v1/files", proto.FileReq{ID: a.ID, Name: a.Name, Data: a.Data}, &res); err != nil {
				return "", fileRefused(err)
			}
			list += "\n- " + res.Path
		}
		return list, nil
	}
	now, err := put(files)
	if err != nil {
		return "", err
	}
	before, err := put(earlier)
	if err != nil {
		s.Log.Warn("files of earlier messages", "session", e.ID, "err", err) // the message matters more
	}
	if now == "" && before == "" {
		return "", nil
	}
	if now != "" {
		now = "\nThe user attached these files to this message. Read them:" + now
	}
	if before != "" {
		before = "\nFiles from earlier messages:" + before
	}
	return filesTag + now + before + "\n</cot-files>", nil
}

func fileRefused(err error) error {
	var ae *agentError
	if !errors.As(err, &ae) {
		return err
	}
	// Not as it is: a missing route would look like a session that has ended.
	if ae.Code == http.StatusNotFound {
		return invalid("this session started in an older version of Cot. It takes files once it has paused, which it does when nobody uses it for a while, or in a new session")
	}
	return invalid("the files could not be saved: %s", ae.Msg)
}
