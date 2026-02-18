package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/xuri/excelize/v2"
)

// Job representa una petición de scraping encolada.
type Job struct {
	ChatID     int64
	Keyword    string
	Location   string
	MaxResults int // 0 = usar default del pool
}

// WorkerPool gestiona la concurrencia de ejecución del scraper.
type WorkerPool struct {
	JobQueue    chan Job
	bot         *tgbotapi.BotAPI
	db          *sql.DB
	pythonPath  string
	scraperPath string
	maxResults  int
	numWorkers  int
}

// NewWorkerPool crea un pool con el canal de jobs y configuración.
func NewWorkerPool(numWorkers int, bot *tgbotapi.BotAPI, db *sql.DB, pythonPath, scraperPath string, maxResults int) *WorkerPool {
	return &WorkerPool{
		JobQueue:    make(chan Job, 50),
		bot:         bot,
		db:          db,
		pythonPath:  pythonPath,
		scraperPath: scraperPath,
		maxResults:  maxResults,
		numWorkers:  numWorkers,
	}
}

// Start lanza las goroutines worker.
func (wp *WorkerPool) Start() {
	for i := 1; i <= wp.numWorkers; i++ {
		go wp.worker(i)
	}
}

// worker es la goroutine que consume jobs del canal.
func (wp *WorkerPool) worker(id int) {
	for job := range wp.JobQueue {
		log.Printf("[WORKER %d] 🚀 Procesando: '%s' en '%s' (chat: %d)",
			id, job.Keyword, job.Location, job.ChatID)

		start := time.Now()
		xlsxPath, err := wp.runScraper(job)
		elapsed := time.Since(start)

		if err != nil {
			log.Printf("[WORKER %d] ❌ Error: %v (%.1fs)", id, err, elapsed.Seconds())
			wp.sendError(job.ChatID, job.Keyword, job.Location, err)
			continue
		}

		log.Printf("[WORKER %d] ✅ Scraping completado en %.1fs → %s", id, elapsed.Seconds(), xlsxPath)

		// Parsear XLSX e insertar en DB
		newCount, dupCount, err := wp.ingestXLSX(xlsxPath, job.Keyword, job.Location)
		if err != nil {
			log.Printf("[WORKER %d] ⚠️ Error ingiriendo XLSX: %v", id, err)
		}

		// Enviar resultados al usuario
		wp.sendResults(job.ChatID, xlsxPath, job.Keyword, job.Location, elapsed, newCount, dupCount)
	}
}

// runScraper ejecuta el script de Python y devuelve la ruta del XLSX generado.
func (wp *WorkerPool) runScraper(job Job) (string, error) {
	absExe, err := filepath.Abs(wp.pythonPath)
	if err != nil {
		return "", fmt.Errorf("ruta de Python inválida: %w", err)
	}

	absScript, err := filepath.Abs(wp.scraperPath)
	if err != nil {
		return "", fmt.Errorf("ruta del scraper inválida: %w", err)
	}

	// Generar ruta de salida temporal
	outputDir := filepath.Join(os.TempDir(), "kartapunto_scrapes")
	os.MkdirAll(outputDir, 0o755)
	outputFile := filepath.Join(outputDir,
		fmt.Sprintf("scrape_%d_%d.xlsx", job.ChatID, time.Now().UnixMilli()))

	// Determinar max-results
	maxResults := wp.maxResults
	if job.MaxResults > 0 {
		maxResults = job.MaxResults
	}

	// Construir el comando
	cmd := exec.Command(absExe, absScript,
		"--keyword", job.Keyword,
		"--location", job.Location,
		"--max-results", strconv.Itoa(maxResults),
		"--output", outputFile,
	)

	var stdout, stderr strings.Builder
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	log.Printf("[SCRAPER] Ejecutando: %s %s --keyword %q --location %q --max-results %d --output %s",
		absExe, absScript, job.Keyword, job.Location, maxResults, outputFile)

	if err := cmd.Run(); err != nil {
		stderrStr := stderr.String()
		if stderrStr != "" {
			log.Printf("[SCRAPER] stderr:\n%s", stderrStr)
		}
		return "", fmt.Errorf("scraper falló: %w", err)
	}

	// El scraper imprime la ruta absoluta en stdout
	xlsxPath := strings.TrimSpace(stdout.String())
	if xlsxPath == "" {
		xlsxPath = outputFile
	}

	if _, err := os.Stat(xlsxPath); os.IsNotExist(err) {
		return "", fmt.Errorf("el XLSX no fue generado: %s", xlsxPath)
	}

	return xlsxPath, nil
}

// ingestXLSX lee el XLSX y lo inserta en la base de datos con deduplicación.
// Devuelve (nuevos, duplicados, error).
func (wp *WorkerPool) ingestXLSX(xlsxPath, keyword, location string) (int, int, error) {
	f, err := excelize.OpenFile(xlsxPath)
	if err != nil {
		return 0, 0, fmt.Errorf("error abriendo XLSX: %w", err)
	}
	defer f.Close()

	// Obtener la primera hoja
	sheetName := f.GetSheetName(0)
	rows, err := f.GetRows(sheetName)
	if err != nil {
		return 0, 0, fmt.Errorf("error leyendo filas: %w", err)
	}

	if len(rows) < 2 {
		return 0, 0, nil // Solo header o vacío
	}

	// Mapear columnas por nombre del header
	header := rows[0]
	colIndex := make(map[string]int)
	for i, col := range header {
		colIndex[strings.TrimSpace(strings.ToLower(col))] = i
	}

	newCount := 0
	dupCount := 0

	for _, row := range rows[1:] {
		lead := Lead{
			BusinessName:   getCell(row, colIndex, "name"),
			Address:        getCell(row, colIndex, "address"),
			Phone:          getCell(row, colIndex, "phone"),
			Website:        getCell(row, colIndex, "website"),
			Category:       getCell(row, colIndex, "category"),
			GoogleMapsURL:  getCell(row, colIndex, "google_maps_url"),
			LeadLabel:      getCell(row, colIndex, "lead_label"),
			SourceKeyword:  keyword,
			SourceLocation: location,
		}

		// Parsear rating
		if ratingStr := getCell(row, colIndex, "rating"); ratingStr != "" {
			if r, err := strconv.ParseFloat(ratingStr, 64); err == nil {
				lead.Rating = r
			}
		}

		// Parsear reviews_count
		if rcStr := getCell(row, colIndex, "reviews_count"); rcStr != "" {
			if rc, err := strconv.Atoi(rcStr); err == nil {
				lead.ReviewsCount = rc
			}
		}

		// Parsear lead_score
		if scoreStr := getCell(row, colIndex, "lead_score"); scoreStr != "" {
			if s, err := strconv.Atoi(scoreStr); err == nil {
				lead.LeadScore = s
			}
		}

		// Saltar filas sin nombre
		if lead.BusinessName == "" {
			continue
		}

		inserted, err := UpsertLead(wp.db, lead)
		if err != nil {
			log.Printf("[DB] Error insertando '%s': %v", lead.BusinessName, err)
			continue
		}

		if inserted {
			newCount++
		} else {
			dupCount++
		}
	}

	log.Printf("[DB] 📊 Ingesta completada: %d nuevos, %d duplicados", newCount, dupCount)
	return newCount, dupCount, nil
}

// getCell obtiene el valor de una celda por nombre de columna.
func getCell(row []string, colIndex map[string]int, colName string) string {
	if idx, ok := colIndex[colName]; ok && idx < len(row) {
		return strings.TrimSpace(row[idx])
	}
	return ""
}

// sendResults envía el XLSX al usuario + resumen de ingesta.
func (wp *WorkerPool) sendResults(chatID int64, xlsxPath, keyword, location string, elapsed time.Duration, newCount, dupCount int) {
	file, err := os.Open(xlsxPath)
	if err != nil {
		log.Printf("[ERROR] No se pudo abrir XLSX para enviar: %v", err)
		wp.sendError(chatID, keyword, location, err)
		return
	}
	defer file.Close()

	fileName := fmt.Sprintf("leads_%s_%s.xlsx",
		sanitize(keyword), sanitize(location))

	doc := tgbotapi.NewDocument(chatID, tgbotapi.FileReader{
		Name:   fileName,
		Reader: file,
	})

	doc.Caption = fmt.Sprintf(
		"✅ *Scraping completado*\n\n"+
			"🔍 *Keyword:* %s\n"+
			"📍 *Ubicación:* %s\n"+
			"⏱️ *Tiempo:* %.0f segundos\n\n"+
			"📊 *Base de datos:*\n"+
			"   🆕 Nuevos: %d\n"+
			"   🔄 Duplicados descartados: %d\n\n"+
			"Usa /siguiente para gestionar tus leads.",
		keyword, location, elapsed.Seconds(), newCount, dupCount)
	doc.ParseMode = "Markdown"

	if _, err := wp.bot.Send(doc); err != nil {
		log.Printf("[ERROR] No se pudo enviar XLSX por Telegram: %v", err)
		return
	}

	os.Remove(xlsxPath)
	log.Printf("[INFO] 📤 XLSX enviado y limpiado: %s", xlsxPath)
}

// sendError envía un mensaje de error al usuario.
func (wp *WorkerPool) sendError(chatID int64, keyword, location string, err error) {
	text := fmt.Sprintf(
		"❌ *Error en el scraping*\n\n"+
			"🔍 *Keyword:* %s\n"+
			"📍 *Ubicación:* %s\n\n"+
			"Detalle: `%s`\n\n"+
			"Intenta de nuevo más tarde o con otros términos.",
		keyword, location, err.Error())

	reply := tgbotapi.NewMessage(chatID, text)
	reply.ParseMode = "Markdown"
	wp.bot.Send(reply)
}

// sanitize limpia un string para usarlo como nombre de archivo.
func sanitize(s string) string {
	s = strings.ToLower(s)
	s = strings.ReplaceAll(s, " ", "_")
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, "/", "_")
	s = strings.ReplaceAll(s, "\\", "_")
	if len(s) > 30 {
		s = s[:30]
	}
	return s
}

// generateExportXLSX crea un archivo XLSX temporal con todos los leads.
func generateExportXLSX(leads []Lead) (string, error) {
	f := excelize.NewFile()
	defer f.Close()

	sheet := "Leads"
	f.SetSheetName("Sheet1", sheet)

	// Header
	headers := []string{
		"ID", "Nombre", "Dirección", "Teléfono", "Website",
		"Categoría", "Rating", "Reseñas", "Google Maps",
		"Score", "Label", "Keyword", "Ubicación",
		"Fecha Scraping", "Status", "Notas",
	}
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		f.SetCellValue(sheet, cell, h)
	}

	// Estilo del header (negrita)
	style, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true},
	})
	f.SetRowStyle(sheet, 1, 1, style)

	// Datos
	for rowIdx, lead := range leads {
		row := rowIdx + 2
		values := []interface{}{
			lead.ID, lead.BusinessName, lead.Address, lead.Phone,
			lead.Website, lead.Category, lead.Rating, lead.ReviewsCount,
			lead.GoogleMapsURL, lead.LeadScore, lead.LeadLabel,
			lead.SourceKeyword, lead.SourceLocation,
			lead.ScrapedAt.Format("2006-01-02 15:04:05"),
			lead.Status, lead.Notes,
		}
		for colIdx, v := range values {
			cell, _ := excelize.CoordinatesToCellName(colIdx+1, row)
			f.SetCellValue(sheet, cell, v)
		}
	}

	// Guardar como archivo temporal
	outputDir := filepath.Join(os.TempDir(), "kartapunto_exports")
	os.MkdirAll(outputDir, 0o755)
	xlsxPath := filepath.Join(outputDir,
		fmt.Sprintf("export_%d.xlsx", time.Now().UnixMilli()))

	if err := f.SaveAs(xlsxPath); err != nil {
		return "", fmt.Errorf("error guardando XLSX: %w", err)
	}

	return xlsxPath, nil
}
