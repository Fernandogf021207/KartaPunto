package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

// handleUpdate procesa cada mensaje entrante del bot.
func handleUpdate(bot *tgbotapi.BotAPI, db *sql.DB, msg *tgbotapi.Message, pool *WorkerPool) {
	if !msg.IsCommand() {
		sendHelp(bot, msg.Chat.ID)
		return
	}

	switch msg.Command() {
	case "start":
		handleStart(bot, msg)
	case "buscar":
		handleBuscar(bot, db, msg, pool)
	case "siguiente":
		handleSiguiente(bot, db, msg.Chat.ID)
	case "resumen":
		handleResumen(bot, db, msg.Chat.ID)
	case "exportar":
		handleExportar(bot, db, msg.Chat.ID)
	case "zona":
		handleZona(bot, db, msg)
	default:
		reply := tgbotapi.NewMessage(msg.Chat.ID,
			"❓ Comando no reconocido. Usa /start para ver la ayuda.")
		bot.Send(reply)
	}
}

// handleStart envía el mensaje de bienvenida con instrucciones.
func handleStart(bot *tgbotapi.BotAPI, msg *tgbotapi.Message) {
	text := `🗺️ *KartaPunto Bot — Mini-CRM de Leads*

¡Hola! Soy tu asistente para encontrar y gestionar leads de negocios en Google Maps.

📋 *Comandos disponibles:*

🔍 *Búsqueda*
` + "`/buscar <keyword> en <ubicación>`" + ` — Buscar negocios
` + "`/buscar <N> <keyword> en <ubicación>`" + ` — Buscar con cantidad específica
` + "`/zona <ubicación>`" + ` — Establecer zona por defecto

📇 *Gestión de Leads*
` + "`/siguiente`" + ` — Ver próximo lead nuevo (con botones)
` + "`/resumen`" + ` — Estado de tu pipeline
` + "`/exportar`" + ` — Descargar Excel con todos los leads

*Ejemplos:*
• ` + "`/buscar Pizzerías en Roma Norte, CDMX`" + `
• ` + "`/buscar 50 Dentistas en Polanco`" + `
• ` + "`/zona Roma Norte, CDMX`" + ` (luego ` + "`/buscar Tacos`" + `)

📊 *Lead Score:*
🔥 *Score 2* — Sin sitio web (lead caliente)
🟡 *Score 1* — Solo redes sociales
⚪ *Score 0* — Ya tiene sitio web propio`

	reply := tgbotapi.NewMessage(msg.Chat.ID, text)
	reply.ParseMode = "Markdown"
	bot.Send(reply)
}

// handleBuscar parsea el argumento y encola el job de scraping.
// Soporta: /buscar keyword en location
//
//	/buscar N keyword en location
func handleBuscar(bot *tgbotapi.BotAPI, db *sql.DB, msg *tgbotapi.Message, pool *WorkerPool) {
	args := msg.CommandArguments()
	if args == "" {
		reply := tgbotapi.NewMessage(msg.Chat.ID,
			"⚠️ Falta el argumento. Usa:\n`/buscar <keyword> en <ubicación>`\n\nEjemplo: `/buscar Cafeterías en Roma Norte, CDMX`")
		reply.ParseMode = "Markdown"
		bot.Send(reply)
		return
	}

	// Detectar cantidad opcional al inicio: "/buscar 50 pizzerías en roma"
	maxResults := 0 // 0 = usar default del worker pool
	parts := strings.Fields(args)
	if len(parts) > 1 {
		if n, err := strconv.Atoi(parts[0]); err == nil && n > 0 {
			maxResults = n
			args = strings.Join(parts[1:], " ")
		}
	}

	// Parsear "keyword en location"
	keyword, location, ok := parseSearchQuery(args)
	if !ok {
		// Si no tiene "en", intentar usar la zona por defecto
		zone := GetUserZone(db, msg.Chat.ID)
		if zone != "" {
			keyword = strings.TrimSpace(args)
			location = zone
			ok = true
		}
	}

	if !ok {
		reply := tgbotapi.NewMessage(msg.Chat.ID,
			"⚠️ No pude entender tu búsqueda. Usa el formato:\n`/buscar <keyword> en <ubicación>`\n\n"+
				"O establece una zona con `/zona Roma Norte` y luego busca solo con `/buscar Tacos`")
		reply.ParseMode = "Markdown"
		bot.Send(reply)
		return
	}

	// Encolar el job
	job := Job{
		ChatID:     msg.Chat.ID,
		Keyword:    keyword,
		Location:   location,
		MaxResults: maxResults,
	}

	select {
	case pool.JobQueue <- job:
		queueLen := len(pool.JobQueue)
		var queueMsg string
		if queueLen == 0 {
			queueMsg = "Un worker lo está procesando ahora."
		} else {
			queueMsg = fmt.Sprintf("Hay %d jobs en cola delante de ti.", queueLen)
		}

		maxStr := "default"
		if maxResults > 0 {
			maxStr = fmt.Sprintf("%d", maxResults)
		}

		reply := tgbotapi.NewMessage(msg.Chat.ID,
			fmt.Sprintf("⏳ *Encolado*\n\n🔍 *Keyword:* %s\n📍 *Ubicación:* %s\n📊 *Max resultados:* %s\n\n%s\nTe avisaré cuando termine.",
				keyword, location, maxStr, queueMsg))
		reply.ParseMode = "Markdown"
		bot.Send(reply)

		log.Printf("[INFO] 📥 Job encolado: '%s' en '%s' (max: %s, chat: %d)",
			keyword, location, maxStr, msg.Chat.ID)

	default:
		reply := tgbotapi.NewMessage(msg.Chat.ID,
			"🚫 La cola está llena. Intenta de nuevo en unos minutos.")
		bot.Send(reply)
	}
}

// handleSiguiente muestra el próximo lead NEW con botones inline.
func handleSiguiente(bot *tgbotapi.BotAPI, db *sql.DB, chatID int64) {
	lead, err := GetNextLead(db)
	if err != nil {
		reply := tgbotapi.NewMessage(chatID,
			fmt.Sprintf("❌ Error consultando leads: `%s`", err.Error()))
		reply.ParseMode = "Markdown"
		bot.Send(reply)
		return
	}

	if lead == nil {
		reply := tgbotapi.NewMessage(chatID,
			"✨ ¡No hay más leads nuevos! Haz otra búsqueda con /buscar para encontrar más.")
		bot.Send(reply)
		return
	}

	sendLeadCard(bot, chatID, lead)
}

// sendLeadCard envía una ficha de lead con botones inline.
func sendLeadCard(bot *tgbotapi.BotAPI, chatID int64, lead *Lead) {
	// Emoji del score
	scoreEmoji := "⚪"
	switch lead.LeadScore {
	case 2:
		scoreEmoji = "🔥"
	case 1:
		scoreEmoji = "🟡"
	}

	// Construir texto de la ficha
	text := fmt.Sprintf("🏢 *%s*\n", lead.BusinessName)

	if lead.Category != "" {
		text += fmt.Sprintf("🏷️ %s\n", lead.Category)
	}
	if lead.Phone != "" {
		text += fmt.Sprintf("📞 %s\n", lead.Phone)
	}
	if lead.Address != "" {
		text += fmt.Sprintf("📍 %s\n", lead.Address)
	}

	text += fmt.Sprintf("\n%s *%s* (Score %d)", scoreEmoji, lead.LeadLabel, lead.LeadScore)

	if lead.Rating > 0 {
		text += fmt.Sprintf("\n⭐ %.1f", lead.Rating)
		if lead.ReviewsCount > 0 {
			text += fmt.Sprintf(" (%d reseñas)", lead.ReviewsCount)
		}
	}

	// Botones inline
	var buttons []tgbotapi.InlineKeyboardButton

	// Botón de mapa (si tiene URL)
	if lead.GoogleMapsURL != "" {
		buttons = append(buttons,
			tgbotapi.NewInlineKeyboardButtonURL("🗺️ Mapa", lead.GoogleMapsURL))
	}

	// Botones de acción
	actionRow := tgbotapi.NewInlineKeyboardRow(
		tgbotapi.NewInlineKeyboardButtonData("✅ Visitado", fmt.Sprintf("visited_%d", lead.ID)),
		tgbotapi.NewInlineKeyboardButtonData("❌ Rechazar", fmt.Sprintf("rejected_%d", lead.ID)),
		tgbotapi.NewInlineKeyboardButtonData("❄️ Congelar", fmt.Sprintf("frozen_%d", lead.ID)),
	)

	var keyboard tgbotapi.InlineKeyboardMarkup
	if len(buttons) > 0 {
		keyboard = tgbotapi.NewInlineKeyboardMarkup(
			tgbotapi.NewInlineKeyboardRow(buttons...),
			actionRow,
		)
	} else {
		keyboard = tgbotapi.NewInlineKeyboardMarkup(actionRow)
	}

	reply := tgbotapi.NewMessage(chatID, text)
	reply.ParseMode = "Markdown"
	reply.ReplyMarkup = keyboard
	bot.Send(reply)
}

// handleCallback procesa las pulsaciones de botones inline.
func handleCallback(bot *tgbotapi.BotAPI, db *sql.DB, callback *tgbotapi.CallbackQuery) {
	data := callback.Data
	parts := strings.SplitN(data, "_", 2)
	if len(parts) != 2 {
		return
	}

	action := parts[0]
	leadID, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return
	}

	var status, emoji, label string
	switch action {
	case "visited":
		status, emoji, label = "VISITED", "✅", "Visitado"
	case "rejected":
		status, emoji, label = "REJECTED", "❌", "Rechazado"
	case "frozen":
		status, emoji, label = "FROZEN", "❄️", "Congelado"
	default:
		return
	}

	if err := UpdateLeadStatus(db, leadID, status); err != nil {
		log.Printf("[ERROR] Error actualizando lead %d: %v", leadID, err)
		callbackResp := tgbotapi.NewCallback(callback.ID, "Error actualizando el lead")
		bot.Request(callbackResp)
		return
	}

	// Responder al callback (quita el "loading" del botón)
	callbackResp := tgbotapi.NewCallback(callback.ID,
		fmt.Sprintf("%s Lead marcado como %s", emoji, label))
	bot.Request(callbackResp)

	// Actualizar el mensaje original para mostrar el nuevo estado
	editText := callback.Message.Text + fmt.Sprintf("\n\n─────────────\n%s *Marcado como %s*", emoji, label)
	edit := tgbotapi.NewEditMessageText(
		callback.Message.Chat.ID,
		callback.Message.MessageID,
		editText,
	)
	edit.ParseMode = "Markdown"
	bot.Send(edit)

	log.Printf("[INFO] %s Lead #%d marcado como %s", emoji, leadID, status)

	// Automáticamente mostrar el siguiente lead
	handleSiguiente(bot, db, callback.Message.Chat.ID)
}

// handleResumen muestra el estado del pipeline.
func handleResumen(bot *tgbotapi.BotAPI, db *sql.DB, chatID int64) {
	summary, err := GetPipelineSummary(db)
	if err != nil {
		reply := tgbotapi.NewMessage(chatID,
			fmt.Sprintf("❌ Error consultando resumen: `%s`", err.Error()))
		reply.ParseMode = "Markdown"
		bot.Send(reply)
		return
	}

	if summary.Total == 0 {
		reply := tgbotapi.NewMessage(chatID,
			"📊 Tu base de datos está vacía. Usa /buscar para encontrar leads.")
		bot.Send(reply)
		return
	}

	text := fmt.Sprintf(`📊 *Estado de tu Pipeline*

🔥 Nuevos:      %d
✅ Visitados:    %d
❌ Rechazados:   %d
❄️ Congelados:   %d
💰 Convertidos:  %d

📦 *Total:       %d*`,
		summary.New, summary.Visited, summary.Rejected,
		summary.Frozen, summary.Converted, summary.Total)

	reply := tgbotapi.NewMessage(chatID, text)
	reply.ParseMode = "Markdown"
	bot.Send(reply)
}

// handleExportar genera un XLSX con todos los leads y lo envía.
func handleExportar(bot *tgbotapi.BotAPI, db *sql.DB, chatID int64) {
	leads, err := ExportLeads(db, "")
	if err != nil {
		reply := tgbotapi.NewMessage(chatID,
			fmt.Sprintf("❌ Error exportando leads: `%s`", err.Error()))
		reply.ParseMode = "Markdown"
		bot.Send(reply)
		return
	}

	if len(leads) == 0 {
		reply := tgbotapi.NewMessage(chatID,
			"📊 No hay leads para exportar. Usa /buscar primero.")
		bot.Send(reply)
		return
	}

	// Generar XLSX
	xlsxPath, err := generateExportXLSX(leads)
	if err != nil {
		reply := tgbotapi.NewMessage(chatID,
			fmt.Sprintf("❌ Error generando Excel: `%s`", err.Error()))
		reply.ParseMode = "Markdown"
		bot.Send(reply)
		return
	}

	// Enviar archivo
	file, err := openAndSend(bot, chatID, xlsxPath,
		fmt.Sprintf("📦 *Exportación completa*\n\n📊 Total leads: %d", len(leads)))
	if err != nil {
		log.Printf("[ERROR] Error enviando XLSX de exportación: %v", err)
	}
	if file != nil {
		file.Close()
	}
}

// handleZona establece la zona por defecto del usuario.
func handleZona(bot *tgbotapi.BotAPI, db *sql.DB, msg *tgbotapi.Message) {
	zone := strings.TrimSpace(msg.CommandArguments())
	if zone == "" {
		// Mostrar zona actual
		currentZone := GetUserZone(db, msg.Chat.ID)
		if currentZone == "" {
			reply := tgbotapi.NewMessage(msg.Chat.ID,
				"📍 No tienes zona configurada.\n\nUsa: `/zona Roma Norte, CDMX`")
			reply.ParseMode = "Markdown"
			bot.Send(reply)
		} else {
			reply := tgbotapi.NewMessage(msg.Chat.ID,
				fmt.Sprintf("📍 Tu zona actual es: *%s*\n\nPuedes cambiarla con `/zona <nueva zona>`", currentZone))
			reply.ParseMode = "Markdown"
			bot.Send(reply)
		}
		return
	}

	if err := SetUserZone(db, msg.Chat.ID, zone); err != nil {
		reply := tgbotapi.NewMessage(msg.Chat.ID,
			fmt.Sprintf("❌ Error guardando zona: `%s`", err.Error()))
		reply.ParseMode = "Markdown"
		bot.Send(reply)
		return
	}

	reply := tgbotapi.NewMessage(msg.Chat.ID,
		fmt.Sprintf("✅ Zona guardada: *%s*\n\nAhora puedes buscar sin especificar ubicación:\n`/buscar Tacos`", zone))
	reply.ParseMode = "Markdown"
	bot.Send(reply)

	log.Printf("[INFO] 📍 Zona configurada para chat %d: %s", msg.Chat.ID, zone)
}

// ── Helpers ──────────────────────────────────────────────────────

// sendHelp envía un mensaje corto de ayuda cuando el usuario envía texto libre.
func sendHelp(bot *tgbotapi.BotAPI, chatID int64) {
	reply := tgbotapi.NewMessage(chatID,
		"👋 Usa /start para ver las instrucciones o /buscar para iniciar una búsqueda.\n\n"+
			"Ejemplo: `/buscar Cafeterías en Roma Norte, CDMX`")
	reply.ParseMode = "Markdown"
	bot.Send(reply)
}

// parseSearchQuery separa "Pizzerías en Roma Norte, CDMX" en keyword y location.
func parseSearchQuery(query string) (keyword, location string, ok bool) {
	lowerQuery := strings.ToLower(query)
	idx := strings.LastIndex(lowerQuery, " en ")
	if idx == -1 {
		return "", "", false
	}

	keyword = strings.TrimSpace(query[:idx])
	location = strings.TrimSpace(query[idx+4:])

	if keyword == "" || location == "" {
		return "", "", false
	}

	return keyword, location, true
}

// openAndSend abre un archivo y lo envía como documento por Telegram.
func openAndSend(bot *tgbotapi.BotAPI, chatID int64, filePath, caption string) (*os.File, error) {
	file, err := os.Open(filePath)
	if err != nil {
		return nil, err
	}

	doc := tgbotapi.NewDocument(chatID, tgbotapi.FileReader{
		Name:   filepath.Base(filePath),
		Reader: file,
	})
	doc.Caption = caption
	doc.ParseMode = "Markdown"

	_, err = bot.Send(doc)
	if err != nil {
		file.Close()
		return nil, err
	}

	// Clean up temp file
	os.Remove(filePath)
	return file, nil
}
