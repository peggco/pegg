package acp

import (
	"context"
	"strings"
	"time"

	json "github.com/goccy/go-json"
	"github.com/peggco/pegg/internal/agent/attach"
	"github.com/peggco/pegg/internal/session"
)

type SessionQueueParams struct {
	Meta      Meta           `json:"_meta,omitempty"`
	SessionId SessionId      `json:"sessionId"`
	ID        string         `json:"id,omitempty"`
	Prompt    []ContentBlock `json:"prompt,omitempty"`
}

type queueListResult struct {
	Queue []QueueItem `json:"queue"`
}

type queueAddResult struct {
	Item  QueueItem   `json:"item"`
	Queue []QueueItem `json:"queue"`
}

type queueRestoreItem struct {
	ID          string            `json:"id"`
	Text        string            `json:"text"`
	Attachments []QueueAttachment `json:"attachments,omitempty"`
}

type queueRemoveResult struct {
	Item  queueRestoreItem `json:"item"`
	Queue []QueueItem      `json:"queue"`
}

func (s *Server) handleSessionQueueAdd(ctx context.Context, params json.RawMessage) (any, error) {
	var req SessionQueueParams
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid _pegg/session/queue/add params"}
	}
	acpSess, rpcErr := s.resolveQueueSession(string(req.SessionId))
	if rpcErr != nil {
		return nil, rpcErr
	}
	if acpSess.PeggSessionID == "" {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "session is not persisted"}
	}
	if len(req.Prompt) == 0 {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "prompt is empty"}
	}
	raw, err := json.Marshal(req.Prompt)
	if err != nil {
		return nil, &RPCError{Code: ErrCodeInternal, Message: "failed to encode prompt"}
	}
	item := session.QueueItem{
		Text:        queueDisplayText(req.Prompt),
		Attachments: queueStoredAttachments(req.Prompt),
		Prompt:      raw,
	}
	saved, err := s.sessions.Enqueue(acpSess.PeggSessionID, item)
	if err != nil {
		return nil, &RPCError{Code: ErrCodeInternal, Message: err.Error()}
	}
	return queueAddResult{
		Item:  toWireQueueItem(saved),
		Queue: s.queueItems(acpSess.PeggSessionID),
	}, nil
}

func (s *Server) handleSessionQueueRemove(ctx context.Context, params json.RawMessage) (any, error) {
	var req SessionQueueParams
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid _pegg/session/queue/remove params"}
	}
	acpSess, rpcErr := s.resolveQueueSession(string(req.SessionId))
	if rpcErr != nil {
		return nil, rpcErr
	}
	if acpSess.PeggSessionID == "" || strings.TrimSpace(req.ID) == "" {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "queue item id is required"}
	}
	item, err := s.sessions.RemoveQueued(acpSess.PeggSessionID, req.ID)
	if err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "queue item not found"}
	}
	return queueRemoveResult{
		Item:  toRestoreItem(item),
		Queue: s.queueItems(acpSess.PeggSessionID),
	}, nil
}

func (s *Server) handleSessionQueueSendNow(ctx context.Context, params json.RawMessage) (any, error) {
	var req SessionQueueParams
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid _pegg/session/queue/send_now params"}
	}
	acpSess, rpcErr := s.resolveQueueSession(string(req.SessionId))
	if rpcErr != nil {
		return nil, rpcErr
	}
	peggID := acpSess.PeggSessionID
	if peggID == "" || strings.TrimSpace(req.ID) == "" {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "queue item id is required"}
	}
	if !s.hasActiveRun(acpSess) {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "no active run for this session"}
	}
	item, err := s.sessions.RemoveQueued(peggID, req.ID)
	if err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "queue item not found"}
	}
	blocks := parseQueueBlocks(item.Prompt)
	input, attachments, err := s.preparePrompt(ctx, acpSess, blocks)
	if err != nil {
		s.restoreQueueItem(peggID, item)
		return nil, &RPCError{Code: ErrCodeInternal, Message: err.Error()}
	}
	if input == "" && len(attachments) == 0 {
		s.restoreQueueItem(peggID, item)
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "queued prompt is empty"}
	}
	var injectErr error
	switch {
	case s.runs != nil:
		injectErr = s.runs.Inject(peggID, input, attachments)
	case acpSess.IsRunning() && acpSess.Agent != nil:
		acpSess.Agent.InjectUserMessage(input, attachments)
	default:
		injectErr = session.ErrRunNotFound
	}
	if injectErr != nil {
		s.restoreQueueItem(peggID, item)
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "no active run for this session"}
	}
	return queueListResult{Queue: s.queueItems(peggID)}, nil
}

func (s *Server) handleSessionQueueList(ctx context.Context, params json.RawMessage) (any, error) {
	var req SessionQueueParams
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &RPCError{Code: ErrCodeInvalidParams, Message: "invalid _pegg/session/queue/list params"}
	}
	acpSess, rpcErr := s.resolveQueueSession(string(req.SessionId))
	if rpcErr != nil {
		return nil, rpcErr
	}
	return queueListResult{Queue: s.queueItems(acpSess.PeggSessionID)}, nil
}

func (s *Server) hasActiveRun(acpSess *ACPSession) bool {
	if s.runs != nil && acpSess.PeggSessionID != "" {
		if active, err := s.runs.Active(acpSess.PeggSessionID); err == nil && active != nil {
			return true
		}
	}
	return acpSess.IsRunning()
}

func (s *Server) restoreQueueItem(peggID string, item *session.QueueItem) {
	if item == nil || peggID == "" {
		return
	}
	_, _ = s.sessions.Enqueue(peggID, session.QueueItem{
		ID:          item.ID,
		Text:        item.Text,
		Attachments: item.Attachments,
		Prompt:      item.Prompt,
		CreatedAt:   item.CreatedAt,
	})
}

func (s *Server) handleSessionQueueChanged(e session.SessionQueueChanged) {
	s.broadcastQueue(e.SessionID)
}

func (s *Server) broadcastQueue(peggSessionID string) {
	if s.sessions == nil || peggSessionID == "" {
		return
	}
	items, err := s.sessions.Queue(peggSessionID)
	if err != nil {
		return
	}
	wire := toWireQueue(items)
	for _, acpSess := range s.sessionsByPeggID(peggSessionID) {
		s.notify(acpSess.ID, SessionUpdate{SessionUpdate: "queue_update", Queue: wire})
	}
}

func (s *Server) notifyQueue(acpSess *ACPSession) {
	if acpSess == nil || acpSess.PeggSessionID == "" || s.sessions == nil {
		return
	}
	s.notify(acpSess.ID, SessionUpdate{SessionUpdate: "queue_update", Queue: s.queueItems(acpSess.PeggSessionID)})
}

func (s *Server) sessionsByPeggID(peggID string) []*ACPSession {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []*ACPSession
	for _, acpSess := range s.active {
		if acpSess.PeggSessionID == peggID {
			out = append(out, acpSess)
		}
	}
	return out
}

func (s *Server) queueItems(peggID string) []QueueItem {
	if s.sessions == nil || peggID == "" {
		return nil
	}
	items, err := s.sessions.Queue(peggID)
	if err != nil {
		return nil
	}
	return toWireQueue(items)
}

func (s *Server) resolveQueueSession(sessionID string) (*ACPSession, *RPCError) {
	if acpSess, ok := s.getSession(sessionID); ok {
		return acpSess, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, acpSess := range s.active {
		if acpSess.PeggSessionID == sessionID {
			return acpSess, nil
		}
	}
	return nil, &RPCError{Code: ErrCodeResourceNotFound, Message: "session not found", Data: map[string]any{"sessionId": sessionID}}
}

func toWireQueue(items []session.QueueItem) []QueueItem {
	if len(items) == 0 {
		return nil
	}
	out := make([]QueueItem, 0, len(items))
	for _, item := range items {
		out = append(out, toWireQueueItem(item))
	}
	return out
}

func toWireQueueItem(item session.QueueItem) QueueItem {
	out := QueueItem{ID: item.ID, Text: item.Text}
	if !item.CreatedAt.IsZero() {
		out.CreatedAt = item.CreatedAt.UTC().Format(time.RFC3339)
	}
	for _, att := range item.Attachments {
		out.Attachments = append(out.Attachments, AttachmentInfo{
			Name:      att.Name,
			MediaType: att.MediaType,
			Type:      att.Type,
			Size:      int64(att.Size),
			Path:      att.Path,
		})
	}
	return out
}

func toRestoreItem(item *session.QueueItem) queueRestoreItem {
	if item == nil {
		return queueRestoreItem{}
	}
	blocks := parseQueueBlocks(item.Prompt)
	atts := queueRestoreAttachments(blocks)
	if len(atts) == 0 && len(item.Attachments) > 0 {
		for _, att := range item.Attachments {
			atts = append(atts, QueueAttachment{
				Name:      att.Name,
				MediaType: att.MediaType,
				Type:      att.Type,
				Size:      int64(att.Size),
				Path:      att.Path,
			})
		}
	}
	text := item.Text
	if text == "" {
		text = queueDisplayText(blocks)
	}
	return queueRestoreItem{ID: item.ID, Text: text, Attachments: atts}
}

func parseQueueBlocks(raw json.RawMessage) []ContentBlock {
	if len(raw) == 0 {
		return nil
	}
	var blocks []ContentBlock
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil
	}
	return blocks
}

func queueDisplayText(blocks []ContentBlock) string {
	var parts []string
	for _, b := range blocks {
		if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}

func queueAttachmentType(mediaType string) string {
	switch {
	case strings.HasPrefix(mediaType, "image/"):
		return "image"
	case strings.HasPrefix(mediaType, "audio/"):
		return "audio"
	case strings.HasPrefix(mediaType, "video/"):
		return "video"
	default:
		return "file"
	}
}

func queueStoredAttachments(blocks []ContentBlock) []session.QueueAttachment {
	infos := queueDisplayAttachments(blocks)
	if len(infos) == 0 {
		return nil
	}
	out := make([]session.QueueAttachment, 0, len(infos))
	for _, info := range infos {
		out = append(out, session.QueueAttachment{
			Name:      info.Name,
			MediaType: info.MediaType,
			Type:      info.Type,
			Path:      info.Path,
			Size:      int(info.Size),
		})
	}
	return out
}

func queueDisplayAttachments(blocks []ContentBlock) []AttachmentInfo {
	var out []AttachmentInfo
	for _, b := range blocks {
		switch b.Type {
		case "image":
			mediaType := defaultMime(b.MimeType, "image/png")
			out = append(out, AttachmentInfo{
				Name:      blockFileName(b, attach.NameForMediaType(mediaType)),
				MediaType: mediaType,
				Type:      "image",
			})
		case "audio":
			mediaType := defaultMime(b.MimeType, "audio/webm")
			out = append(out, AttachmentInfo{
				Name:      blockFileName(b, attach.NameForMediaType(mediaType)),
				MediaType: mediaType,
				Type:      "audio",
			})
		case "resource":
			if b.Resource == nil {
				continue
			}
			r := b.Resource
			mediaType := defaultMime(r.MimeType, b.MimeType)
			out = append(out, AttachmentInfo{
				Name:      blockFileName(b, resourceName(r.URI)),
				MediaType: mediaType,
				Type:      queueAttachmentType(mediaType),
				Path:      localPath(r.URI),
			})
		case "resource_link":
			path := localPath(b.URI)
			name := blockFileName(b, resourceName(b.URI))
			if name == "" {
				name = "attachment"
			}
			out = append(out, AttachmentInfo{
				Name:      name,
				MediaType: strings.TrimSpace(b.MimeType),
				Type:      queueAttachmentType(b.MimeType),
				Path:      path,
			})
		}
	}
	return out
}

func queueRestoreAttachments(blocks []ContentBlock) []QueueAttachment {
	var out []QueueAttachment
	for _, b := range blocks {
		switch b.Type {
		case "image":
			if strings.TrimSpace(b.Data) == "" {
				continue
			}
			mediaType := defaultMime(b.MimeType, "image/png")
			out = append(out, QueueAttachment{
				Name:      blockFileName(b, attach.NameForMediaType(mediaType)),
				MediaType: mediaType,
				Type:      "image",
				Data:      b.Data,
			})
		case "audio":
			if strings.TrimSpace(b.Data) == "" {
				continue
			}
			mediaType := defaultMime(b.MimeType, "audio/webm")
			out = append(out, QueueAttachment{
				Name:      blockFileName(b, attach.NameForMediaType(mediaType)),
				MediaType: mediaType,
				Type:      "audio",
				Data:      b.Data,
			})
		case "resource":
			if b.Resource == nil {
				continue
			}
			r := b.Resource
			mediaType := defaultMime(r.MimeType, b.MimeType)
			item := QueueAttachment{
				Name:      blockFileName(b, resourceName(r.URI)),
				MediaType: mediaType,
				Type:      queueAttachmentType(mediaType),
				Path:      localPath(r.URI),
			}
			switch {
			case r.Blob != "":
				item.Data = r.Blob
			case r.Text != "":
				item.Text = r.Text
			}
			out = append(out, item)
		case "resource_link":
			path := localPath(b.URI)
			name := blockFileName(b, resourceName(b.URI))
			if name == "" {
				name = "attachment"
			}
			out = append(out, QueueAttachment{
				Name:      name,
				MediaType: strings.TrimSpace(b.MimeType),
				Type:      queueAttachmentType(b.MimeType),
				Path:      path,
			})
		}
	}
	return out
}
