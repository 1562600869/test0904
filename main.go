package main

import (
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

var db *sql.DB

type Recipe struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	Style     string  `json:"style"`
	MaltKg    float64 `json:"malt_kg"`
	HopG      float64 `json:"hop_g"`
	Yeast     string  `json:"yeast"`
	TargetOG  float64 `json:"target_og"`
	CreatedAt string  `json:"created_at"`
}

type Batch struct {
	ID        int64   `json:"id"`
	RecipeID  int64   `json:"recipe_id"`
	RecipeName string `json:"recipe_name,omitempty"`
	Style      string `json:"style,omitempty"`
	BrewDate  string  `json:"brew_date"`
	VolumeL   float64 `json:"volume_l"`
	CreatedAt string  `json:"created_at"`
}

type FermentationLog struct {
	ID        int64   `json:"id"`
	BatchID   int64   `json:"batch_id"`
	TempC     float64 `json:"temp_c"`
	LoggedAt  string  `json:"logged_at"`
	Style     string  `json:"style,omitempty"`
	InRange   *bool   `json:"in_range,omitempty"`
	MinTemp   float64 `json:"min_temp,omitempty"`
	MaxTemp   float64 `json:"max_temp,omitempty"`
}

type Tasting struct {
	ID         int64   `json:"id"`
	BatchID    int64   `json:"batch_id"`
	Bitterness int     `json:"bitterness"`
	Aroma      int     `json:"aroma"`
	Mouthfeel  int     `json:"mouthfeel"`
	Notes      string  `json:"notes"`
	AvgScore   float64 `json:"avg_score"`
	CreatedAt  string  `json:"created_at"`
	BatchLabel string `json:"batch_label,omitempty"`
}

type StyleAvg struct {
	Style       string  `json:"style"`
	Count       int     `json:"count"`
	AvgBitter   float64 `json:"avg_bitterness"`
	AvgAroma    float64 `json:"avg_aroma"`
	AvgMouth    float64 `json:"avg_mouthfeel"`
	AvgOverall  float64 `json:"avg_overall"`
}

var styleTempRanges = map[string][2]float64{
	"IPA":   {15.0, 22.0},
	"世涛":    {15.0, 20.0},
	"小麦":    {16.0, 22.0},
	"比利时":   {16.0, 24.0},
	"淡艾尔":   {15.0, 21.0},
	"其他":    {14.0, 24.0},
}

var validStyles = map[string]bool{
	"IPA": true, "世涛": true, "小麦": true, "比利时": true, "淡艾尔": true, "其他": true,
}

func isValidStyle(s string) bool { return validStyles[s] }
func isValidScore(s int) bool   { return s >= 1 && s <= 10 }

func initDB(dbPath string) error {
	var err error
	db, err = sql.Open("sqlite3", dbPath)
	if err != nil {
		return err
	}

	schema := `
	CREATE TABLE IF NOT EXISTS recipes (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		style TEXT NOT NULL,
		malt_kg REAL NOT NULL,
		hop_g REAL NOT NULL,
		yeast TEXT NOT NULL,
		target_og REAL NOT NULL,
		created_at DATETIME DEFAULT (datetime('now','localtime'))
	);

	CREATE TABLE IF NOT EXISTS batches (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		recipe_id INTEGER NOT NULL,
		brew_date TEXT NOT NULL,
		volume_l REAL NOT NULL,
		created_at DATETIME DEFAULT (datetime('now','localtime')),
		FOREIGN KEY (recipe_id) REFERENCES recipes(id)
	);

	CREATE TABLE IF NOT EXISTS fermentation_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		batch_id INTEGER NOT NULL,
		temp_c REAL NOT NULL,
		logged_at DATETIME DEFAULT (datetime('now','localtime')),
		FOREIGN KEY (batch_id) REFERENCES batches(id)
	);

	CREATE TABLE IF NOT EXISTS tastings (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		batch_id INTEGER NOT NULL,
		bitterness INTEGER NOT NULL CHECK(bitterness BETWEEN 1 AND 10),
		aroma INTEGER NOT NULL CHECK(aroma BETWEEN 1 AND 10),
		mouthfeel INTEGER NOT NULL CHECK(mouthfeel BETWEEN 1 AND 10),
		notes TEXT DEFAULT '',
		created_at DATETIME DEFAULT (datetime('now','localtime')),
		FOREIGN KEY (batch_id) REFERENCES batches(id)
	);
	`
	_, err = db.Exec(schema)
	return err
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func recipesHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := db.Query("SELECT id, name, style, malt_kg, hop_g, yeast, target_og, created_at FROM recipes ORDER BY id DESC")
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		defer rows.Close()
		var recipes []Recipe
		for rows.Next() {
			var rc Recipe
			rows.Scan(&rc.ID, &rc.Name, &rc.Style, &rc.MaltKg, &rc.HopG, &rc.Yeast, &rc.TargetOG, &rc.CreatedAt)
			recipes = append(recipes, rc)
		}
		if recipes == nil {
			recipes = []Recipe{}
		}
		writeJSON(w, 200, recipes)

	case http.MethodPost:
		var rc Recipe
		if err := json.NewDecoder(r.Body).Decode(&rc); err != nil {
			writeError(w, 400, "invalid JSON")
			return
		}
		if rc.Name == "" || rc.Style == "" || rc.Yeast == "" {
			writeError(w, 400, "name, style, yeast are required")
			return
		}
		if !isValidStyle(rc.Style) {
			writeError(w, 400, "invalid beer style")
			return
		}
		if rc.MaltKg <= 0 {
			writeError(w, 400, "malt_kg must be positive")
			return
		}
		if rc.HopG <= 0 {
			writeError(w, 400, "hop_g must be positive")
			return
		}
		res, err := db.Exec("INSERT INTO recipes (name, style, malt_kg, hop_g, yeast, target_og) VALUES (?,?,?,?,?,?)",
			rc.Name, rc.Style, rc.MaltKg, rc.HopG, rc.Yeast, rc.TargetOG)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		rc.ID, _ = res.LastInsertId()
		writeJSON(w, 201, rc)

	case http.MethodDelete:
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/recipes"), "/")
		if len(parts) == 2 && parts[1] != "" {
			id, err := strconv.ParseInt(parts[1], 10, 64)
			if err != nil {
				writeError(w, 400, "invalid id")
				return
			}
			_, err = db.Exec("DELETE FROM recipes WHERE id=?", id)
			if err != nil {
				writeError(w, 500, err.Error())
				return
			}
			writeJSON(w, 200, map[string]string{"status": "deleted"})
			return
		}
		writeError(w, 400, "id required")

	default:
		writeError(w, 405, "method not allowed")
	}
}

func batchesHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		rows, err := db.Query(`SELECT b.id, b.recipe_id, r.name, r.style, b.brew_date, b.volume_l, b.created_at
			FROM batches b JOIN recipes r ON b.recipe_id=r.id ORDER BY b.id DESC`)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		defer rows.Close()
		var batches []Batch
		for rows.Next() {
			var b Batch
			rows.Scan(&b.ID, &b.RecipeID, &b.RecipeName, &b.Style, &b.BrewDate, &b.VolumeL, &b.CreatedAt)
			batches = append(batches, b)
		}
		if batches == nil {
			batches = []Batch{}
		}
		writeJSON(w, 200, batches)

	case http.MethodPost:
		var b Batch
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			writeError(w, 400, "invalid JSON")
			return
		}
		if b.RecipeID == 0 || b.BrewDate == "" {
			writeError(w, 400, "recipe_id and brew_date are required")
			return
		}
		res, err := db.Exec("INSERT INTO batches (recipe_id, brew_date, volume_l) VALUES (?,?,?)",
			b.RecipeID, b.BrewDate, b.VolumeL)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		b.ID, _ = res.LastInsertId()
		writeJSON(w, 201, b)

	default:
		writeError(w, 405, "method not allowed")
	}
}

func fermentationHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		batchIDStr := r.URL.Query().Get("batch_id")
		if batchIDStr == "" {
			writeError(w, 400, "batch_id required")
			return
		}
		batchID, _ := strconv.ParseInt(batchIDStr, 10, 64)

		var style string
		db.QueryRow(`SELECT r.style FROM batches b JOIN recipes r ON b.recipe_id=r.id WHERE b.id=?`, batchID).Scan(&style)

		rng, ok := styleTempRanges[style]
		if !ok {
			rng = styleTempRanges["其他"]
		}

		rows, err := db.Query("SELECT id, batch_id, temp_c, logged_at FROM fermentation_logs WHERE batch_id=? ORDER BY logged_at", batchID)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		defer rows.Close()
		var logs []FermentationLog
		for rows.Next() {
			var fl FermentationLog
			rows.Scan(&fl.ID, &fl.BatchID, &fl.TempC, &fl.LoggedAt)
			fl.Style = style
			inRange := fl.TempC >= rng[0] && fl.TempC <= rng[1]
			fl.InRange = &inRange
			fl.MinTemp = rng[0]
			fl.MaxTemp = rng[1]
			logs = append(logs, fl)
		}
		if logs == nil {
			logs = []FermentationLog{}
		}
		writeJSON(w, 200, logs)

	case http.MethodPost:
		var fl FermentationLog
		if err := json.NewDecoder(r.Body).Decode(&fl); err != nil {
			writeError(w, 400, "invalid JSON")
			return
		}
		if fl.BatchID == 0 {
			writeError(w, 400, "batch_id required")
			return
		}

		var style string
		db.QueryRow(`SELECT r.style FROM batches b JOIN recipes r ON b.recipe_id=r.id WHERE b.id=?`, fl.BatchID).Scan(&style)

		rng, ok := styleTempRanges[style]
		if !ok {
			rng = styleTempRanges["其他"]
		}

		res, err := db.Exec("INSERT INTO fermentation_logs (batch_id, temp_c) VALUES (?,?)", fl.BatchID, fl.TempC)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		fl.ID, _ = res.LastInsertId()
		inRange := fl.TempC >= rng[0] && fl.TempC <= rng[1]
		fl.InRange = &inRange
		fl.MinTemp = rng[0]
		fl.MaxTemp = rng[1]
		fl.Style = style
		fl.LoggedAt = time.Now().Format("2006-01-02 15:04:05")
		writeJSON(w, 201, fl)

	default:
		writeError(w, 405, "method not allowed")
	}
}

func tastingsHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		batchIDStr := r.URL.Query().Get("batch_id")
		query := `SELECT t.id, t.batch_id, t.bitterness, t.aroma, t.mouthfeel, t.notes, t.created_at,
			(b.recipe_id || '-' || b.brew_date)
			FROM tastings t JOIN batches b ON t.batch_id=b.id`
		var rows *sql.Rows
		var err error
		if batchIDStr != "" {
			query += " WHERE t.batch_id=? ORDER BY t.id DESC"
			rows, err = db.Query(query, batchIDStr)
		} else {
			query += " ORDER BY t.id DESC"
			rows, err = db.Query(query)
		}
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		defer rows.Close()
		var tastings []Tasting
		for rows.Next() {
			var t Tasting
			rows.Scan(&t.ID, &t.BatchID, &t.Bitterness, &t.Aroma, &t.Mouthfeel, &t.Notes, &t.CreatedAt, &t.BatchLabel)
			t.AvgScore = float64(t.Bitterness+t.Aroma+t.Mouthfeel) / 3.0
			tastings = append(tastings, t)
		}
		if tastings == nil {
			tastings = []Tasting{}
		}
		writeJSON(w, 200, tastings)

	case http.MethodPost:
		var t Tasting
		if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
			writeError(w, 400, "invalid JSON")
			return
		}
		if t.BatchID == 0 {
			writeError(w, 400, "batch_id required")
			return
		}
		if !isValidScore(t.Bitterness) || !isValidScore(t.Aroma) || !isValidScore(t.Mouthfeel) {
			writeError(w, 400, "scores must be integers between 1 and 10")
			return
		}
		res, err := db.Exec("INSERT INTO tastings (batch_id, bitterness, aroma, mouthfeel, notes) VALUES (?,?,?,?,?)",
			t.BatchID, t.Bitterness, t.Aroma, t.Mouthfeel, t.Notes)
		if err != nil {
			writeError(w, 500, err.Error())
			return
		}
		t.ID, _ = res.LastInsertId()
		t.AvgScore = float64(t.Bitterness+t.Aroma+t.Mouthfeel) / 3.0
		writeJSON(w, 201, t)

	default:
		writeError(w, 405, "method not allowed")
	}
}

func styleAvgHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, 405, "method not allowed")
		return
	}

	style := r.URL.Query().Get("style")
	if style == "" {
		var avgs []StyleAvg
		for s := range styleTempRanges {
			avgs = append(avgs, calcStyleAvg(s))
		}
		if avgs == nil {
			avgs = []StyleAvg{}
		}
		writeJSON(w, 200, avgs)
		return
	}

	avg := calcStyleAvg(style)
	writeJSON(w, 200, avg)
}

func calcStyleAvg(style string) StyleAvg {
	var sa StyleAvg
	sa.Style = style
	db.QueryRow(`SELECT COUNT(*), COALESCE(AVG(t.bitterness),0), COALESCE(AVG(t.aroma),0),
		COALESCE(AVG(t.mouthfeel),0),
		COALESCE(AVG((t.bitterness+t.aroma+t.mouthfeel)/3.0),0)
		FROM tastings t
		JOIN batches b ON t.batch_id=b.id
		JOIN recipes r ON b.recipe_id=r.id
		WHERE r.style=?`, style).Scan(&sa.Count, &sa.AvgBitter, &sa.AvgAroma, &sa.AvgMouth, &sa.AvgOverall)
	return sa
}

func main() {
	port := flag.Int("port", 7700, "server port")
	flag.Parse()

	dbPath := "brewtool.db"
	if err := initDB(dbPath); err != nil {
		log.Fatalf("Failed to init DB: %v", err)
	}
	defer db.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/recipes", recipesHandler)
	mux.HandleFunc("/api/recipes/", recipesHandler)
	mux.HandleFunc("/api/batches", batchesHandler)
	mux.HandleFunc("/api/fermentation", fermentationHandler)
	mux.HandleFunc("/api/tastings", tastingsHandler)
	mux.HandleFunc("/api/style-avg", styleAvgHandler)

	fs := http.FileServer(http.Dir("static"))
	mux.Handle("/", fs)

	addr := fmt.Sprintf(":%d", *port)
	fmt.Fprintf(os.Stderr, "🍺 精酿啤酒管理工具启动 http://localhost%s\n", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}
