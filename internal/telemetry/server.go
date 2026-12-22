package telemetry

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	wsWriteWait  = 5 * time.Second
	wsPongWait   = 60 * time.Second
	wsPingPeriod = 25 * time.Second
)

// Server 提供带 Bearer Token 鉴权的 HTTP 快照与 WebSocket 实时推送服务
type Server struct {
	aggregator   *Aggregator
	token        string
	pushInterval time.Duration
	upgrader     websocket.Upgrader

	mu      sync.Mutex
	clients map[*wsClient]struct{}
	dirtyCh chan struct{}
	stopCh  chan struct{}
	stopOnce sync.Once
}

type wsClient struct {
	conn *websocket.Conn
	send chan []byte
}

// NewServer 创建遥测推送服务
func NewServer(aggregator *Aggregator, token string, pushInterval time.Duration) (*Server, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("TELEMETRY_TOKEN 不能为空")
	}
	if pushInterval < 100*time.Millisecond {
		pushInterval = 100 * time.Millisecond
	}

	s := &Server{
		aggregator:   aggregator,
		token:        token,
		pushInterval: pushInterval,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 4096,
			CheckOrigin: func(r *http.Request) bool {
				// 该接口由 Bearer Token 鉴权保护，允许后端代理或已授权客户端连接
				return true
			},
		},
		clients: make(map[*wsClient]struct{}),
		dirtyCh: make(chan struct{}, 1),
		stopCh:  make(chan struct{}),
	}
	aggregator.SetOnDirty(s.NotifyDirty)
	go s.broadcastLoop()
	return s, nil
}

// Handler 返回可直接挂载到 http.Server 的路由处理器
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealthz)
	mux.HandleFunc("/api/v1/telemetry/snapshot", s.withAuth(s.handleSnapshot))
	mux.HandleFunc("/api/v1/telemetry/ws", s.withAuth(s.handleWS))
	return mux
}

// NotifyDirty 通知广播循环有新的遥测数据
func (s *Server) NotifyDirty() {
	select {
	case s.dirtyCh <- struct{}{}:
	default:
	}
}

// Close 停止广播循环并断开所有客户端
func (s *Server) Close() {
	s.stopOnce.Do(func() {
		close(s.stopCh)
		s.mu.Lock()
		for c := range s.clients {
			close(c.send)
			delete(s.clients, c)
		}
		s.mu.Unlock()
	})
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.isAuthorized(r) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		next(w, r)
	}
}

func (s *Server) isAuthorized(r *http.Request) bool {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	const prefix = "Bearer "
	if len(auth) <= len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
		return false
	}
	provided := strings.TrimSpace(auth[len(prefix):])
	if len(provided) != len(s.token) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(s.token)) == 1
}

func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	payload, err := json.Marshal(s.aggregator.Snapshot())
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(payload)
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("⚠️ [遥测WS] 升级连接失败: %v", err)
		return
	}

	client := &wsClient{
		conn: conn,
		send: make(chan []byte, 4),
	}

	s.mu.Lock()
	select {
	case <-s.stopCh:
		s.mu.Unlock()
		_ = conn.Close()
		return
	default:
		s.clients[client] = struct{}{}
	}
	s.mu.Unlock()

	// 连接建立后立即推送一次完整快照
	if initial, err := json.Marshal(s.aggregator.Snapshot()); err == nil {
		client.enqueueLatest(initial)
	}

	go s.writePump(client)
	s.readPump(client)
}

func (s *Server) unregister(client *wsClient) {
	s.mu.Lock()
	if _, ok := s.clients[client]; ok {
		delete(s.clients, client)
		close(client.send)
	}
	s.mu.Unlock()
}

func (s *Server) readPump(client *wsClient) {
	defer func() {
		s.unregister(client)
		_ = client.conn.Close()
	}()

	client.conn.SetReadLimit(4096)
	_ = client.conn.SetReadDeadline(time.Now().Add(wsPongWait))
	client.conn.SetPongHandler(func(string) error {
		return client.conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})

	for {
		if _, _, err := client.conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (s *Server) writePump(client *wsClient) {
	ticker := time.NewTicker(wsPingPeriod)
	defer func() {
		ticker.Stop()
		_ = client.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-client.send:
			_ = client.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if !ok {
				_ = client.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := client.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = client.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := client.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (c *wsClient) enqueueLatest(payload []byte) {
	select {
	case c.send <- payload:
	default:
		// 丢弃积压旧帧，始终保证客户端拿到最新快照
		select {
		case <-c.send:
		default:
		}
		select {
		case c.send <- payload:
		default:
		}
	}
}

func (s *Server) broadcastLoop() {
	pushTicker := time.NewTicker(s.pushInterval)
	durationTicker := time.NewTicker(1 * time.Second)
	defer pushTicker.Stop()
	defer durationTicker.Stop()

	dirty := false
	for {
		select {
		case <-s.stopCh:
			return
		case <-s.dirtyCh:
			dirty = true
		case <-pushTicker.C:
			if !dirty {
				continue
			}
			dirty = false
			s.broadcastSnapshot()
		case <-durationTicker.C:
			// 行驶中或充电中每秒推送一次，保证车机端行程/已充时长秒级跳动
			if s.aggregator.IsTripActive() || s.aggregator.IsChargeActive() {
				dirty = false
				s.broadcastSnapshot()
			}
		}
	}
}

func (s *Server) broadcastSnapshot() {
	s.mu.Lock()
	if len(s.clients) == 0 {
		s.mu.Unlock()
		return
	}
	clients := make([]*wsClient, 0, len(s.clients))
	for c := range s.clients {
		clients = append(clients, c)
	}
	s.mu.Unlock()

	payload, err := json.Marshal(s.aggregator.Snapshot())
	if err != nil {
		return
	}
	for _, c := range clients {
		c.enqueueLatest(payload)
	}
}

// ListenAndServe 启动 HTTP/WS 服务并在 ctx 取消时优雅关闭
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.Close()
		return httpSrv.Shutdown(shutdownCtx)
	case err := <-errCh:
		s.Close()
		return err
	}
}
