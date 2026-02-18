package main

import (
	"database/sql"
	"log"
	"os"
	"strconv"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/joho/godotenv"
)

func main() {
	// ── Cargar .env ──────────────────────────────────────────────
	if err := godotenv.Load(); err != nil {
		log.Println("[WARN] No se encontró archivo .env, usando variables de entorno del sistema")
	}

	token := os.Getenv("TELEGRAM_BOT_TOKEN")
	if token == "" {
		log.Fatal("[FATAL] TELEGRAM_BOT_TOKEN no está definido. Configúralo en .env")
	}

	// ── Configuración ────────────────────────────────────────────
	pythonPath := getEnvOrDefault("PYTHON_PATH", ".venv/Scripts/python.exe")
	scraperPath := getEnvOrDefault("SCRAPER_PATH", "scraper/scraper.py")
	dbPath := getEnvOrDefault("DB_PATH", "leads.db")
	maxWorkers := getEnvIntOrDefault("MAX_WORKERS", 2)
	maxResults := getEnvIntOrDefault("MAX_RESULTS_DEFAULT", 20)

	// ── Inicializar Base de Datos ────────────────────────────────
	db, err := InitDB(dbPath)
	if err != nil {
		log.Fatalf("[FATAL] Error inicializando base de datos: %v", err)
	}
	defer db.Close()

	// ── Crear bot de Telegram ────────────────────────────────────
	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		log.Fatalf("[FATAL] Error conectando al bot de Telegram: %v", err)
	}

	log.Printf("[INFO] ✅ Bot conectado como @%s", bot.Self.UserName)

	// ── Iniciar Worker Pool ──────────────────────────────────────
	pool := NewWorkerPool(maxWorkers, bot, db, pythonPath, scraperPath, maxResults)
	pool.Start()
	log.Printf("[INFO] 🏭 Worker Pool iniciado con %d workers", maxWorkers)

	// ── Long-polling de updates ──────────────────────────────────
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60

	updates := bot.GetUpdatesChan(u)

	log.Println("[INFO] 🔄 Escuchando mensajes de Telegram...")

	for update := range updates {
		// Manejar callbacks de botones inline
		if update.CallbackQuery != nil {
			handleCallback(bot, db, update.CallbackQuery)
			continue
		}

		if update.Message == nil {
			continue
		}
		handleUpdate(bot, db, update.Message, pool)
	}
}

// ── Helpers de configuración ─────────────────────────────────────

func getEnvOrDefault(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}

func getEnvIntOrDefault(key string, fallback int) int {
	if val := os.Getenv(key); val != "" {
		if n, err := strconv.Atoi(val); err == nil {
			return n
		}
	}
	return fallback
}

// Suppress unused import warning for database/sql
var _ *sql.DB
