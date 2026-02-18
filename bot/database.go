package main

import (
	"database/sql"
	"fmt"
	"log"
	"time"

	_ "modernc.org/sqlite"
)

// Lead representa un lead de negocio en la base de datos.
type Lead struct {
	ID             int64
	BusinessName   string
	Address        string
	Phone          string
	Website        string
	Category       string
	Rating         float64
	ReviewsCount   int
	GoogleMapsURL  string
	LeadScore      int
	LeadLabel      string
	SourceKeyword  string
	SourceLocation string
	ScrapedAt      time.Time
	Status         string
	Notes          string
}

// InitDB abre (o crea) la base de datos SQLite y ejecuta el schema.
func InitDB(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("error abriendo DB: %w", err)
	}

	// Configuración de performance
	pragmas := []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
		"PRAGMA foreign_keys=ON",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			return nil, fmt.Errorf("error ejecutando %s: %w", p, err)
		}
	}

	// Schema principal: leads
	leadsSchema := `
	CREATE TABLE IF NOT EXISTS leads (
		id              INTEGER PRIMARY KEY AUTOINCREMENT,
		business_name   TEXT NOT NULL,
		address         TEXT,
		phone           TEXT,
		website         TEXT,
		category        TEXT,
		rating          REAL,
		reviews_count   INTEGER,
		google_maps_url TEXT,
		lead_score      INTEGER DEFAULT 0,
		lead_label      TEXT,
		source_keyword  TEXT,
		source_location TEXT,
		scraped_at      DATETIME DEFAULT CURRENT_TIMESTAMP,
		status          TEXT DEFAULT 'NEW',
		notes           TEXT,
		UNIQUE(business_name, phone)
	);`

	if _, err := db.Exec(leadsSchema); err != nil {
		return nil, fmt.Errorf("error creando tabla leads: %w", err)
	}

	// Schema auxiliar: user_settings (para /zona)
	settingsSchema := `
	CREATE TABLE IF NOT EXISTS user_settings (
		chat_id  INTEGER PRIMARY KEY,
		zone     TEXT DEFAULT ''
	);`

	if _, err := db.Exec(settingsSchema); err != nil {
		return nil, fmt.Errorf("error creando tabla user_settings: %w", err)
	}

	log.Printf("[DB] ✅ Base de datos inicializada: %s", path)
	return db, nil
}

// UpsertLead inserta un lead. Si ya existe (mismo nombre+teléfono), lo ignora.
// Devuelve true si fue insertado (nuevo), false si ya existía.
func UpsertLead(db *sql.DB, lead Lead) (bool, error) {
	result, err := db.Exec(`
		INSERT INTO leads (
			business_name, address, phone, website, category,
			rating, reviews_count, google_maps_url,
			lead_score, lead_label, source_keyword, source_location
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(business_name, phone) DO NOTHING
	`,
		lead.BusinessName, lead.Address, lead.Phone, lead.Website, lead.Category,
		lead.Rating, lead.ReviewsCount, lead.GoogleMapsURL,
		lead.LeadScore, lead.LeadLabel, lead.SourceKeyword, lead.SourceLocation,
	)
	if err != nil {
		return false, fmt.Errorf("error insertando lead: %w", err)
	}

	rows, _ := result.RowsAffected()
	return rows > 0, nil
}

// GetNextLead devuelve el siguiente lead con status 'NEW'.
func GetNextLead(db *sql.DB) (*Lead, error) {
	row := db.QueryRow(`
		SELECT id, business_name, address, phone, website, category,
		       rating, reviews_count, google_maps_url,
		       lead_score, lead_label, source_keyword, source_location,
		       scraped_at, status, COALESCE(notes, '')
		FROM leads
		WHERE status = 'NEW'
		ORDER BY lead_score DESC, id ASC
		LIMIT 1
	`)

	var lead Lead
	var scrapedAt string
	err := row.Scan(
		&lead.ID, &lead.BusinessName, &lead.Address, &lead.Phone,
		&lead.Website, &lead.Category, &lead.Rating, &lead.ReviewsCount,
		&lead.GoogleMapsURL, &lead.LeadScore, &lead.LeadLabel,
		&lead.SourceKeyword, &lead.SourceLocation, &scrapedAt,
		&lead.Status, &lead.Notes,
	)
	if err == sql.ErrNoRows {
		return nil, nil // No hay leads nuevos
	}
	if err != nil {
		return nil, fmt.Errorf("error leyendo lead: %w", err)
	}

	lead.ScrapedAt, _ = time.Parse("2006-01-02 15:04:05", scrapedAt)
	return &lead, nil
}

// UpdateLeadStatus cambia el status de un lead.
func UpdateLeadStatus(db *sql.DB, leadID int64, status string) error {
	result, err := db.Exec("UPDATE leads SET status = ? WHERE id = ?", status, leadID)
	if err != nil {
		return fmt.Errorf("error actualizando status: %w", err)
	}
	rows, _ := result.RowsAffected()
	if rows == 0 {
		return fmt.Errorf("lead con ID %d no encontrado", leadID)
	}
	return nil
}

// PipelineSummary contiene el conteo de leads por status.
type PipelineSummary struct {
	New       int
	Visited   int
	Rejected  int
	Frozen    int
	Converted int
	Total     int
}

// GetPipelineSummary devuelve el conteo de leads agrupados por status.
func GetPipelineSummary(db *sql.DB) (*PipelineSummary, error) {
	rows, err := db.Query("SELECT status, COUNT(*) FROM leads GROUP BY status")
	if err != nil {
		return nil, fmt.Errorf("error consultando pipeline: %w", err)
	}
	defer rows.Close()

	summary := &PipelineSummary{}
	for rows.Next() {
		var status string
		var count int
		if err := rows.Scan(&status, &count); err != nil {
			continue
		}
		summary.Total += count
		switch status {
		case "NEW":
			summary.New = count
		case "VISITED":
			summary.Visited = count
		case "REJECTED":
			summary.Rejected = count
		case "FROZEN":
			summary.Frozen = count
		case "CONVERTED":
			summary.Converted = count
		}
	}
	return summary, nil
}

// ExportLeads devuelve todos los leads, opcionalmente filtrados por status.
func ExportLeads(db *sql.DB, statusFilter string) ([]Lead, error) {
	query := `
		SELECT id, business_name, address, phone, website, category,
		       rating, reviews_count, google_maps_url,
		       lead_score, lead_label, source_keyword, source_location,
		       scraped_at, status, COALESCE(notes, '')
		FROM leads
	`
	var args []interface{}
	if statusFilter != "" {
		query += " WHERE status = ?"
		args = append(args, statusFilter)
	}
	query += " ORDER BY lead_score DESC, id ASC"

	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("error exportando leads: %w", err)
	}
	defer rows.Close()

	var leads []Lead
	for rows.Next() {
		var lead Lead
		var scrapedAt string
		if err := rows.Scan(
			&lead.ID, &lead.BusinessName, &lead.Address, &lead.Phone,
			&lead.Website, &lead.Category, &lead.Rating, &lead.ReviewsCount,
			&lead.GoogleMapsURL, &lead.LeadScore, &lead.LeadLabel,
			&lead.SourceKeyword, &lead.SourceLocation, &scrapedAt,
			&lead.Status, &lead.Notes,
		); err != nil {
			continue
		}
		lead.ScrapedAt, _ = time.Parse("2006-01-02 15:04:05", scrapedAt)
		leads = append(leads, lead)
	}
	return leads, nil
}

// SetUserZone guarda la zona por defecto de un usuario.
func SetUserZone(db *sql.DB, chatID int64, zone string) error {
	_, err := db.Exec(`
		INSERT INTO user_settings (chat_id, zone) VALUES (?, ?)
		ON CONFLICT(chat_id) DO UPDATE SET zone = excluded.zone
	`, chatID, zone)
	return err
}

// GetUserZone obtiene la zona por defecto de un usuario.
func GetUserZone(db *sql.DB, chatID int64) string {
	var zone string
	err := db.QueryRow("SELECT zone FROM user_settings WHERE chat_id = ?", chatID).Scan(&zone)
	if err != nil {
		return ""
	}
	return zone
}
