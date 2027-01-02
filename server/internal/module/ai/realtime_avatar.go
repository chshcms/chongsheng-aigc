package ai

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/chongsheng-aigc/server/internal/core"
	"gorm.io/gorm"
)

const (
	avatarSessionTTL       = 30 * time.Minute
	avatarSessionMax       = 200
	avatarEventHistoryMax  = 500
	avatarSubscriberBuffer = 128
	avatarPollInterval     = 900 * time.Millisecond
	avatarTaskTimeout      = 20 * time.Minute
)

// RealtimeAvatarEvent 实时数字人会话事件；通过 SSE 推送，分段生成完成后即可播放。
type RealtimeAvatarEvent struct {
	Seq        int64  `json:"seq"`
	Type       string `json:"type"`
	SessionID  string `json:"sessionId"`
	SegmentID  string `json:"segmentId,omitempty"`
	TaskID     string `json:"taskId,omitempty"`
	RequestID  string `json:"requestId,omitempty"`
	Status     string `json:"status,omitempty"`
	AssetID    string `json:"assetId,omitempty"`
	URL        string `json:"url,omitempty"`
	Mime       string `json:"mime,omitempty"`
	DurationMs int    `json:"durationMs,omitempty"`
	Message    string `json:"message,omitempty"`
	CreatedAt  string `json:"createdAt,omitempty"`
}

// RealtimeAvatarSession 实时数字人会话：保存固定形象、厂商与订阅者，按提交顺序产出分段视频。
type RealtimeAvatarSession struct {
	ID          string
	TenantID    string
	ProviderKey string
	Model       string
	Image       string
	Mode        string
	Voice       string
	Scene       string
	UserType    string
	UserID      string
	CreatedAt   time.Time
	lastActive  time.Time
	// Streaming 为 true 时走厂商实时流式链路（如 Vidu 组件版：WS 推 PCM + ARTC 实时视频）。
	Streaming bool
	stream    *viduRealtimeStream

	mu     sync.Mutex
	seq    int64
	closed bool
	events []RealtimeAvatarEvent
	subs   map[chan RealtimeAvatarEvent]struct{}
	done   chan struct{}
}

// avatarSessionManager 管理内存态会话，按最后活跃时间清理。
type avatarSessionManager struct {
	mu       sync.Mutex
	sessions map[string]*RealtimeAvatarSession
}

func newAvatarSessionManager() *avatarSessionManager {
	return &avatarSessionManager{sessions: map[string]*RealtimeAvatarSession{}}
}

func (m *avatarSessionManager) put(s *RealtimeAvatarSession) {
	m.mu.Lock()
	now := time.Now()
	var stale []*RealtimeAvatarSession
	for id, old := range m.sessions {
		old.mu.Lock()
		expired := now.Sub(old.lastActive) > avatarSessionTTL
		old.mu.Unlock()
		if expired {
			stale = append(stale, old)
			delete(m.sessions, id)
		}
	}
	if len(m.sessions) >= avatarSessionMax {
		var oldestID string
		var oldestAt time.Time
		for id, s := range m.sessions {
			s.mu.Lock()
			at := s.lastActive
			s.mu.Unlock()
			if oldestID == "" || at.Before(oldestAt) {
				oldestID, oldestAt = id, at
			}
		}
		if oldestID != "" {
			if old, ok := m.sessions[oldestID]; ok {
				stale = append(stale, old)
			}
			delete(m.sessions, oldestID)
		}
	}
	m.sessions[s.ID] = s
	m.mu.Unlock()
	for _, old := range stale {
		closeAvatarSessionChannels(old)
	}
}

func (m *avatarSessionManager) get(id string) (*RealtimeAvatarSession, bool) {
	m.mu.Lock()
	s, ok := m.sessions[id]
	if !ok {
		m.mu.Unlock()
		return nil, false
	}
	s.mu.Lock()
	expired := time.Since(s.lastActive) > avatarSessionTTL
	s.mu.Unlock()
	if expired {
		delete(m.sessions, id)
		m.mu.Unlock()
		closeAvatarSessionChannels(s)
		return nil, false
	}
	m.mu.Unlock()
	return s, true
}

func (m *avatarSessionManager) remove(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, id)
}

// closeAvatarSessionChannels 标记会话关闭、停止跟踪协程并断开全部事件订阅。
func closeAvatarSessionChannels(sess *RealtimeAvatarSession) {
	sess.mu.Lock()
	if sess.closed {
		sess.mu.Unlock()
		return
	}
	sess.closed = true
	stream := sess.stream
	close(sess.done)
	for ch := range sess.subs {
		close(ch)
		delete(sess.subs, ch)
	}
	sess.mu.Unlock()
	if stream != nil {
		stream.Hangup()
	}
}

// RealtimeAvatarSessionInput 创建实时数字人会话入参。
type RealtimeAvatarSessionInput struct {
	Image       string
	Mode        string
	Voice       string
	ProviderKey string
	Model       string
	Scene       string
	UserType    string
	UserID      string
	TenantID    string
}

// RealtimeAvatarSessionView 创建会话返回视图。
type RealtimeAvatarSessionView struct {
	ID             string             `json:"id"`
	Provider       string             `json:"provider"`
	Model          string             `json:"model"`
	Mode           string             `json:"mode"`
	Scene          string             `json:"scene"`
	CreatedAt      string             `json:"createdAt"`
	TTLSeconds     int                `json:"ttlSeconds"`
	EventsPath     string             `json:"eventsPath"`
	UtterancesPath string             `json:"utterancesPath"`
	Streaming      bool               `json:"streaming,omitempty"`
	RTC            *RealtimeAvatarRTC `json:"rtc,omitempty"`
}

// CreateRealtimeAvatarSession 创建实时数字人会话，校验形象与厂商可用性。
func (s *Service) CreateRealtimeAvatarSession(ctx context.Context, in RealtimeAvatarSessionInput) (*RealtimeAvatarSessionView, error) {
	if in.Image == "" {
		return nil, core.BadRequest("请上传人物形象图片")
	}
	rp, err := s.resolve(ctx, CapRealtimeDigitalHuman, in.ProviderKey, in.Model)
	if err != nil {
		return nil, err
	}
	userType := in.UserType
	if userType == "" {
		userType = "member"
	}
	scene := in.Scene
	if scene == "" {
		scene = "digital_human.realtime"
	}
	now := time.Now()
	sess := &RealtimeAvatarSession{
		ID:          core.NewID(),
		TenantID:    in.TenantID,
		ProviderKey: rp.ProviderKey,
		Model:       rp.Model,
		Image:       in.Image,
		Mode:        normalizeDigitalHumanMode(in.Mode),
		Voice:       in.Voice,
		Scene:       scene,
		UserType:    userType,
		UserID:      in.UserID,
		CreatedAt:   now,
		lastActive:  now,
		subs:        map[chan RealtimeAvatarEvent]struct{}{},
		done:        make(chan struct{}),
	}
	var viewRTC *RealtimeAvatarRTC
	if isViduRealtimeStreaming(rp) {
		stream, rtc, err := s.openViduRealtimeSession(ctx, sess, rp)
		if err != nil {
			return nil, err
		}
		sess.Streaming = true
		sess.stream = stream
		viewRTC = rtc
	}
	s.avatarSessions.put(sess)
	return &RealtimeAvatarSessionView{
		ID:             sess.ID,
		Provider:       sess.ProviderKey,
		Model:          sess.Model,
		Mode:           sess.Mode,
		Scene:          sess.Scene,
		CreatedAt:      now.UTC().Format(time.RFC3339),
		TTLSeconds:     int(avatarSessionTTL.Seconds()),
		EventsPath:     "/digital-human/realtime/sessions/" + sess.ID + "/events",
		UtterancesPath: "/digital-human/realtime/sessions/" + sess.ID + "/utterances",
		Streaming:      sess.Streaming,
		RTC:            viewRTC,
	}, nil
}

// getRealtimeAvatarSession 按 ID 取会话并校验租户与用户归属。
func (s *Service) getRealtimeAvatarSession(id string, auth *core.AuthContext) (*RealtimeAvatarSession, error) {
	sess, ok := s.avatarSessions.get(id)
	if !ok {
		return nil, core.AITaskNotFound("实时数字人会话不存在或已过期")
	}
	if auth != nil {
		if sess.TenantID != "" && auth.TenantID != "" && sess.TenantID != auth.TenantID {
			return nil, core.AITaskNotFound("实时数字人会话不存在或已过期")
		}
		if !aiOwnedBy(auth, sess.UserType, sess.UserID) {
			return nil, core.AITaskNotFound("实时数字人会话不存在或已过期")
		}
	}
	return sess, nil
}

// RealtimeAvatarUtteranceInput 提交一句话术/音频入参。
type RealtimeAvatarUtteranceInput struct {
	Text  string
	Audio string
	// PCM 为 24kHz 单声道 s16le 的 base64 音频，供实时流式数字人直接推流。
	PCM string
	// ActionText 为数字人动作描述（Vidu type=9）；为空时按讲解文本自动生成动作引导。
	ActionText string
	Mode       string
	Voice      string
	RequestID  string
}

// RealtimeAvatarUtteranceView 提交后的分段视图。
type RealtimeAvatarUtteranceView struct {
	SessionID string `json:"sessionId"`
	SegmentID string `json:"segmentId"`
	TaskID    string `json:"taskId"`
	RequestID string `json:"requestId"`
	Status    string `json:"status"`
}

// SubmitRealtimeAvatarUtterance 提交一段讲解：复用数字人任务链路（含点数预检与计费），
// 后台轮询任务完成后通过 SSE 推送 segment.ready，客户端按序播放。
func (s *Service) SubmitRealtimeAvatarUtterance(ctx context.Context, sessionID string, in RealtimeAvatarUtteranceInput) (*RealtimeAvatarUtteranceView, error) {
	auth := core.AuthFrom(ctx)
	sess, err := s.getRealtimeAvatarSession(sessionID, auth)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	closed := sess.closed
	sess.lastActive = time.Now()
	sess.mu.Unlock()
	if closed {
		return nil, core.AITaskStatus("实时数字人会话已关闭")
	}
	text := in.Text
	if text == "" && in.Audio == "" && in.PCM == "" {
		return nil, core.BadRequest("请提供讲解文本或驱动音频")
	}
	mode := in.Mode
	if mode == "" {
		mode = sess.Mode
	}
	voice := in.Voice
	if voice == "" {
		voice = sess.Voice
	}
	requestID := in.RequestID
	if requestID == "" {
		requestID = core.NewID()
	}
	segmentID := core.NewID()
	if sess.Streaming {
		return s.submitRealtimeAvatarStreamUtterance(ctx, sess, in, normalizeDigitalHumanMode(mode), requestID, segmentID)
	}
	view, _, err := s.createDigitalHumanTask(ctx, CreateDigitalHumanInput{
		Prompt:      text,
		Image:       sess.Image,
		Audio:       in.Audio,
		Voice:       voice,
		Mode:        mode,
		ProviderKey: sess.ProviderKey,
		Model:       sess.Model,
		Scene:       sess.Scene,
		RequestID:   requestID,
		UserType:    sess.UserType,
		UserID:      sess.UserID,
	}, CapRealtimeDigitalHuman)
	if err != nil {
		return nil, err
	}
	taskID := view.ID
	sessionEventPublish(sess, RealtimeAvatarEvent{
		Type: "segment.queued", SegmentID: segmentID, TaskID: taskID,
		RequestID: requestID, Status: TaskQueued, Message: text,
	})
	workerCtx := context.WithoutCancel(ctx)
	go s.trackRealtimeAvatarSegment(workerCtx, sess, segmentID, taskID, requestID)
	return &RealtimeAvatarUtteranceView{
		SessionID: sess.ID,
		SegmentID: segmentID,
		TaskID:    taskID,
		RequestID: requestID,
		Status:    TaskQueued,
	}, nil
}

// trackRealtimeAvatarSegment 轮询数字人任务状态并推送事件。
func (s *Service) trackRealtimeAvatarSegment(ctx context.Context, sess *RealtimeAvatarSession, segmentID, taskID, requestID string) {
	deadline := time.Now().Add(avatarTaskTimeout)
	for {
		select {
		case <-sess.done:
			return
		default:
		}
		if time.Now().After(deadline) {
			sessionEventPublish(sess, RealtimeAvatarEvent{
				Type: "segment.failed", SegmentID: segmentID, TaskID: taskID, RequestID: requestID,
				Status: TaskFailed, Message: "数字人生成超时，请重新提交本段",
			})
			return
		}
		var task GenerationTask
		err := s.conn(ctx).Where("id = ?", taskID).First(&task).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				sessionEventPublish(sess, RealtimeAvatarEvent{
					Type: "segment.failed", SegmentID: segmentID, TaskID: taskID, RequestID: requestID,
					Status: TaskFailed, Message: "数字人任务不存在",
				})
				return
			}
			time.Sleep(avatarPollInterval)
			continue
		}
		switch task.Status {
		case TaskSucceeded:
			ev := RealtimeAvatarEvent{
				Type: "segment.ready", SegmentID: segmentID, TaskID: taskID,
				RequestID: requestID, Status: TaskSucceeded,
			}
			if taskView, verr := s.taskView(ctx, task); verr == nil && taskView != nil {
				if len(taskView.Assets) > 0 {
					a := taskView.Assets[0]
					ev.AssetID = a.ID
					ev.URL = a.URL
					ev.Mime = a.Mime
					ev.DurationMs = a.DurationMs
				}
				if dur, ok := taskView.Result["duration"].(float64); ok && ev.DurationMs == 0 {
					ev.DurationMs = int(dur * 1000)
				}
			}
			sessionEventPublish(sess, ev)
			return
		case TaskFailed, TaskCanceled, TaskBlocked:
			msg := task.ErrorMsg
			if msg == "" {
				msg = "数字人生成失败"
			}
			sessionEventPublish(sess, RealtimeAvatarEvent{
				Type: "segment.failed", SegmentID: segmentID, TaskID: taskID, RequestID: requestID,
				Status: task.Status, Message: msg,
			})
			return
		}
		select {
		case <-sess.done:
			return
		case <-time.After(avatarPollInterval):
		}
	}
}

// CloseRealtimeAvatarSession 关闭会话：停止事件订阅并移除会话，已提交任务继续在后台完成与计费。
func (s *Service) CloseRealtimeAvatarSession(ctx context.Context, id string) error {
	auth := core.AuthFrom(ctx)
	sess, err := s.getRealtimeAvatarSession(id, auth)
	if err != nil {
		return err
	}
	sessionEventPublish(sess, RealtimeAvatarEvent{Type: "session.closed", Status: "closed"})
	closeAvatarSessionChannels(sess)
	s.avatarSessions.remove(id)
	return nil
}

// RealtimeAvatarSessionMeta 会话订阅前返回的元信息。
type RealtimeAvatarSessionMeta struct {
	SessionID  string             `json:"sessionId"`
	Provider   string             `json:"provider"`
	Model      string             `json:"model"`
	Mode       string             `json:"mode"`
	CreatedAt  string             `json:"createdAt"`
	ReplayFrom int64              `json:"replayFrom"`
	Streaming  bool               `json:"streaming,omitempty"`
	RTC        *RealtimeAvatarRTC `json:"rtc,omitempty"`
}

// SubscribeRealtimeAvatarSessionEvents 获取历史事件快照并订阅后续事件。
func (s *Service) SubscribeRealtimeAvatarSessionEvents(ctx context.Context, id string) (*RealtimeAvatarSession, []RealtimeAvatarEvent, chan RealtimeAvatarEvent, func(), error) {
	auth := core.AuthFrom(ctx)
	sess, err := s.getRealtimeAvatarSession(id, auth)
	if err != nil {
		return nil, nil, nil, nil, err
	}
	sess.mu.Lock()
	sess.lastActive = time.Now()
	history := append([]RealtimeAvatarEvent(nil), sess.events...)
	ch := make(chan RealtimeAvatarEvent, avatarSubscriberBuffer)
	if sess.closed {
		close(ch)
	} else {
		sess.subs[ch] = struct{}{}
	}
	sess.mu.Unlock()
	unsub := func() {
		sess.mu.Lock()
		if _, ok := sess.subs[ch]; ok {
			delete(sess.subs, ch)
		}
		sess.mu.Unlock()
	}
	return sess, history, ch, unsub, nil
}

// sessionEventPublish 追加历史事件并广播给订阅者（慢消费者由历史回放兜底）。
func sessionEventPublish(sess *RealtimeAvatarSession, ev RealtimeAvatarEvent) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.closed {
		return
	}
	sess.seq++
	ev.Seq = sess.seq
	ev.SessionID = sess.ID
	ev.CreatedAt = time.Now().UTC().Format(time.RFC3339)
	sess.events = append(sess.events, ev)
	if len(sess.events) > avatarEventHistoryMax {
		sess.events = sess.events[len(sess.events)-avatarEventHistoryMax:]
	}
	for ch := range sess.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}
