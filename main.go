// Roleplay Logger Web Server (Go)
// -----------------------------------------------------------------------------
// 科学的根拠に基づいたロープレ練習記録のWebアプリ。
// 標準ライブラリのみで構成 (依存ゼロ・シングルバイナリで運用可能)。
//
// 採用フレームワーク (出典):
//   * Deliberate Practice    — Ericsson, K.A. (1993) Psychological Review 100(3)
//   * SMART Goals            — Doran, G.T. (1981) Management Review 70(11)
//   * BARS                   — Smith, P.C. & Kendall, L.M. (1963)
//   * SBI Feedback           — Center for Creative Leadership
//   * After Action Review    — U.S. Army / Morrison & Meliza (1999)
//   * Self-Determination     — Deci, E.L. & Ryan, R.M. (2000)
//   * Kirkpatrick 4 Levels   — Kirkpatrick, D.L. (1959/1994)
//   * Feedback Power         — Hattie, J. & Timperley, H. (2007) RER 77(1)
//
// 起動:
//   go run .                  # http://localhost:8080
//   PORT=3000 go run .        # ポート変更
//
// データ:
//   ./data/records.jsonl  (JSON Lines形式・追記専用)
// -----------------------------------------------------------------------------

package main

import (
	"crypto/rand"
	"embed"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed templates/*.html
var tmplFS embed.FS

const (
	defaultPort = "8080"
	dataDir     = "data"
	dataFile    = "data/records.jsonl"
)

// =====================================================================
// データモデル
// =====================================================================

type SmartGoal struct {
	Specific   string `json:"specific"`
	Measurable string `json:"measurable"`
	Achievable string `json:"achievable"`
	Relevant   string `json:"relevant"`
	TimeBound  string `json:"time_bound"`
}

// BARSItem: Behaviorally Anchored Rating Scale (Smith & Kendall 1963)
// 観察可能な行動を評価尺度に紐づけることで主観バイアスを抑制する。
type BARSItem struct {
	Competency     string `json:"competency"`
	Score          int    `json:"score"`            // 1..=5
	AnchorObserved string `json:"anchor_observed"`  // 観察された具体行動
}

// SBIFeedback: Situation-Behavior-Impact (CCL)
// 観察可能な事実だけで構成し、人格評価を避ける。
type SBIFeedback struct {
	Situation string `json:"situation"`
	Behavior  string `json:"behavior"`
	Impact    string `json:"impact"`
}

// AfterActionReview: U.S. Army標準のリフレクションフレーム。
type AfterActionReview struct {
	Intended   string `json:"intended"`
	Actual     string `json:"actual"`
	WhyGap     string `json:"why_gap"`
	NextAction string `json:"next_action"`
}

type KPT struct {
	Keep    []string `json:"keep"`
	Problem []string `json:"problem"`
	Try     []string `json:"try"`
}

// SDTCheck: Self-Determination Theory (Deci & Ryan 2000)
// 内発的動機の3軸を1-7で測定。
type SDTCheck struct {
	Autonomy    int `json:"autonomy"`
	Competence  int `json:"competence"`
	Relatedness int `json:"relatedness"`
}

type Record struct {
	ID                  string             `json:"id"`
	CreatedAt           time.Time          `json:"created_at"`
	Player              string             `json:"player"`
	Partner             string             `json:"partner"`
	Observer            string             `json:"observer"`
	Scenario            string             `json:"scenario"`
	DurationMinutes     int                `json:"duration_minutes"`
	Goal                SmartGoal          `json:"goal"`
	BARS                []BARSItem         `json:"bars"`
	Feedback            []SBIFeedback      `json:"feedback"`
	AAR                 AfterActionReview  `json:"aar"`
	KPT                 KPT                `json:"kpt"`
	SDT                 SDTCheck           `json:"sdt"`
	KirkpatrickReaction int                `json:"kirkpatrick_reaction"`
	NextPracticeDate    string             `json:"next_practice_date,omitempty"`
}

func (r Record) AverageBARS() float64 {
	if len(r.BARS) == 0 {
		return 0
	}
	sum := 0
	for _, b := range r.BARS {
		sum += b.Score
	}
	return float64(sum) / float64(len(r.BARS))
}

func (r *Record) Validate() error {
	if strings.TrimSpace(r.Player) == "" {
		return errors.New("演者名は必須です")
	}
	if r.DurationMinutes <= 0 {
		return errors.New("実施時間は1分以上で入力してください")
	}
	if r.KirkpatrickReaction < 1 || r.KirkpatrickReaction > 5 {
		return errors.New("Kirkpatrick L1反応は1〜5で入力してください")
	}
	if len(r.BARS) == 0 {
		return errors.New("BARS評価項目を1つ以上記入してください")
	}
	for _, b := range r.BARS {
		if b.Score < 1 || b.Score > 5 {
			return fmt.Errorf("BARSスコア(%s)は1〜5で入力してください", b.Competency)
		}
	}
	for label, v := range map[string]int{
		"自律感": r.SDT.Autonomy,
		"有能感": r.SDT.Competence,
		"関係性": r.SDT.Relatedness,
	} {
		if v < 1 || v > 7 {
			return fmt.Errorf("SDT %s は1〜7で入力してください", label)
		}
	}
	return nil
}

// =====================================================================
// ストレージ (JSON Lines + ファイルロック相当の Mutex)
// =====================================================================

type Store struct {
	mu   sync.Mutex
	path string
}

func NewStore(path string) *Store { return &Store{path: path} }

func (s *Store) Append(r Record) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(s.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	return enc.Encode(r)
}

func (s *Store) All() ([]Record, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.Open(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []Record
	dec := json.NewDecoder(f)
	for dec.More() {
		var r Record
		if err := dec.Decode(&r); err != nil {
			log.Printf("warn: skip broken record: %v", err)
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return hex.EncodeToString(b)
}

// =====================================================================
// HTTP ハンドラ
// =====================================================================

type Server struct {
	store *Store
	tmpl  *template.Template
}

func NewServer(store *Store) (*Server, error) {
	t, err := template.New("").Funcs(template.FuncMap{
		"formatTime": func(t time.Time) string { return t.Format("2006-01-02 15:04") },
		"avg":        func(r Record) string { return fmt.Sprintf("%.2f", r.AverageBARS()) },
		"join":       func(s []string) string { return strings.Join(s, "、") },
	}).ParseFS(tmplFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	return &Server{store: store, tmpl: t}, nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", s.handleIndex)
	mux.HandleFunc("/records", s.handleRecordsForm)   // POST: フォーム送信
	mux.HandleFunc("/records.csv", s.handleExportCSV) // GET: CSV書き出し
	mux.HandleFunc("/api/records", s.handleAPIRecords) // JSON API
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	return logging(mux)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	records, err := s.store.All()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	data := map[string]any{
		"Records":     records,
		"FlashError":  r.URL.Query().Get("err"),
		"FlashOK":     r.URL.Query().Get("ok"),
		"BARSAnchors": []string{
			"1: 期待行動が見られない / 妨げ行動が散見",
			"2: 期待行動が部分的・一貫性なし",
			"3: 期待行動を概ね実行 (標準)",
			"4: 安定して実行・状況適応あり",
			"5: 模範的・他者の学習リソース",
		},
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, "index.html", data); err != nil {
		log.Printf("template error: %v", err)
	}
}

func (s *Server) handleRecordsForm(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	rec, err := parseFormToRecord(r)
	if err != nil {
		http.Redirect(w, r, "/?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	if err := rec.Validate(); err != nil {
		http.Redirect(w, r, "/?err="+url.QueryEscape(err.Error()), http.StatusSeeOther)
		return
	}
	if err := s.store.Append(rec); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	msg := fmt.Sprintf("保存しました (平均BARS %.2f)", rec.AverageBARS())
	http.Redirect(w, r, "/?ok="+url.QueryEscape(msg), http.StatusSeeOther)
}

func (s *Server) handleAPIRecords(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		records, err := s.store.All()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(records)
	case http.MethodPost:
		var rec Record
		if err := json.NewDecoder(r.Body).Decode(&rec); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		rec.ID = newID()
		rec.CreatedAt = time.Now()
		if err := rec.Validate(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := s.store.Append(rec); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(rec)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleExportCSV(w http.ResponseWriter, _ *http.Request) {
	records, err := s.store.All()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="roleplay_records.csv"`)
	cw := csv.NewWriter(w)
	defer cw.Flush()
	_ = cw.Write([]string{
		"id", "created_at", "player", "partner", "observer", "scenario",
		"duration_min", "avg_bars", "kirkpatrick_l1",
		"sdt_autonomy", "sdt_competence", "sdt_relatedness", "next_practice_date",
	})
	for _, r := range records {
		_ = cw.Write([]string{
			r.ID,
			r.CreatedAt.Format(time.RFC3339),
			r.Player, r.Partner, r.Observer, r.Scenario,
			strconv.Itoa(r.DurationMinutes),
			fmt.Sprintf("%.2f", r.AverageBARS()),
			strconv.Itoa(r.KirkpatrickReaction),
			strconv.Itoa(r.SDT.Autonomy),
			strconv.Itoa(r.SDT.Competence),
			strconv.Itoa(r.SDT.Relatedness),
			r.NextPracticeDate,
		})
	}
}

// =====================================================================
// フォーム→Record 変換
// =====================================================================

func parseFormToRecord(r *http.Request) (Record, error) {
	atoi := func(key string) int { v, _ := strconv.Atoi(r.FormValue(key)); return v }
	splitLines := func(s string) []string {
		out := []string{}
		for _, line := range strings.Split(s, "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				out = append(out, line)
			}
		}
		return out
	}

	rec := Record{
		ID:              newID(),
		CreatedAt:       time.Now(),
		Player:          strings.TrimSpace(r.FormValue("player")),
		Partner:         strings.TrimSpace(r.FormValue("partner")),
		Observer:        strings.TrimSpace(r.FormValue("observer")),
		Scenario:        strings.TrimSpace(r.FormValue("scenario")),
		DurationMinutes: atoi("duration"),
		Goal: SmartGoal{
			Specific:   r.FormValue("smart_s"),
			Measurable: r.FormValue("smart_m"),
			Achievable: r.FormValue("smart_a"),
			Relevant:   r.FormValue("smart_r"),
			TimeBound:  r.FormValue("smart_t"),
		},
		AAR: AfterActionReview{
			Intended:   r.FormValue("aar_intended"),
			Actual:     r.FormValue("aar_actual"),
			WhyGap:     r.FormValue("aar_why"),
			NextAction: r.FormValue("aar_next"),
		},
		KPT: KPT{
			Keep:    splitLines(r.FormValue("kpt_keep")),
			Problem: splitLines(r.FormValue("kpt_problem")),
			Try:     splitLines(r.FormValue("kpt_try")),
		},
		SDT: SDTCheck{
			Autonomy:    atoi("sdt_a"),
			Competence:  atoi("sdt_c"),
			Relatedness: atoi("sdt_r"),
		},
		KirkpatrickReaction: atoi("reaction"),
		NextPracticeDate:    r.FormValue("next_date"),
	}

	// BARS 配列
	comps := r.Form["bars_comp"]
	scores := r.Form["bars_score"]
	anchors := r.Form["bars_anchor"]
	for i := range comps {
		if strings.TrimSpace(comps[i]) == "" {
			continue
		}
		score := 0
		if i < len(scores) {
			score, _ = strconv.Atoi(scores[i])
		}
		anchor := ""
		if i < len(anchors) {
			anchor = anchors[i]
		}
		rec.BARS = append(rec.BARS, BARSItem{
			Competency:     strings.TrimSpace(comps[i]),
			Score:          score,
			AnchorObserved: strings.TrimSpace(anchor),
		})
	}

	// SBI 配列
	sits := r.Form["sbi_situation"]
	behs := r.Form["sbi_behavior"]
	imps := r.Form["sbi_impact"]
	for i := range sits {
		if strings.TrimSpace(sits[i]) == "" && (i >= len(behs) || strings.TrimSpace(behs[i]) == "") {
			continue
		}
		beh, imp := "", ""
		if i < len(behs) {
			beh = behs[i]
		}
		if i < len(imps) {
			imp = imps[i]
		}
		rec.Feedback = append(rec.Feedback, SBIFeedback{
			Situation: strings.TrimSpace(sits[i]),
			Behavior:  strings.TrimSpace(beh),
			Impact:    strings.TrimSpace(imp),
		})
	}

	return rec, nil
}

// =====================================================================
// ミドルウェア
// =====================================================================

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%-6s %-20s %s", r.Method, r.URL.Path, time.Since(start))
	})
}

// =====================================================================
// main
// =====================================================================

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		log.Fatalf("cannot create data dir: %v", err)
	}
	store := NewStore(dataFile)
	srv, err := NewServer(store)
	if err != nil {
		log.Fatalf("server init: %v", err)
	}
	addr := ":" + port
	log.Printf("Roleplay Logger listening on http://localhost%s", addr)
	server := &http.Server{
		Addr:              addr,
		Handler:           srv.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

