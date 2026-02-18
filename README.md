# KartaPunto 🗺️

**Google Maps Lead Scraper + Mini-CRM de Telegram**

Scraper de Google Maps que extrae datos de negocios locales, los clasifica como leads según su presencia web, y los gestiona desde un bot de Telegram con base de datos SQLite integrada.

---

## ¿Qué hace?

- 🔍 **Scraping** de Google Maps: nombre, teléfono, dirección, web, rating
- 🔥 **Lead Score** automático: sin web (2) → solo redes (1) → tiene web (0)
- 🤖 **Bot de Telegram** como interfaz: busca, gestiona y exporta desde el celular
- 🗄️ **SQLite** para persistencia y deduplicación automática de leads
- 📊 **Exportación a Excel** (.xlsx) con un comando

---

## Stack

| Capa | Tecnología |
|------|-----------|
| Scraper | Python 3.11+, Playwright, pandas, openpyxl |
| Bot / Orquestador | Go 1.21+, go-telegram-bot-api, modernc/sqlite, excelize |
| Base de datos | SQLite (embebida, sin servidor) |

---

## Instalación

### Requisitos previos
- [Go 1.21+](https://go.dev/dl/)
- [Python 3.11+](https://www.python.org/downloads/)
- Un bot de Telegram (créalo con [@BotFather](https://t.me/BotFather))

### 1. Clonar el repositorio

```bash
git clone https://github.com/Fernandogf021207/KartaPunto.git
cd KartaPunto
```

### 2. Configurar el entorno Python

```bash
# Crear entorno virtual
python -m venv .venv

# Activar (Windows)
.venv\Scripts\activate

# Instalar dependencias
pip install -r scraper/requirements.txt

# Instalar navegadores de Playwright
playwright install chromium
```

### 3. Configurar el bot de Go

```bash
# Instalar dependencias de Go
go mod download
```

### 4. Configurar variables de entorno

Crea un archivo `.env` en la raíz del proyecto:

```env
TELEGRAM_BOT_TOKEN=TU_TOKEN_DE_BOTFATHER
PYTHON_PATH=.venv/Scripts/python.exe      # Windows
# PYTHON_PATH=.venv/bin/python3           # Linux/Mac
SCRAPER_PATH=scraper/scraper.py
MAX_WORKERS=2
MAX_RESULTS_DEFAULT=20
DB_PATH=leads.db
```

### 5. Ejecutar

```bash
go run ./bot/
```

---

## Comandos del Bot

| Comando | Descripción |
|---------|-------------|
| `/start` | Muestra la ayuda |
| `/buscar <keyword> en <ubicación>` | Inicia un scraping |
| `/buscar <N> <keyword> en <ubicación>` | Scraping con cantidad específica |
| `/zona <ubicación>` | Establece zona por defecto |
| `/siguiente` | Muestra el próximo lead nuevo con botones |
| `/resumen` | Estado del pipeline (Nuevos / Visitados / etc.) |
| `/exportar` | Descarga Excel con todos los leads |

### Ejemplo de uso

```
/buscar 20 Pizzerías en Roma Norte, CDMX
/zona Roma Norte, CDMX
/buscar Mecánicos          ← usa la zona guardada
/siguiente                 ← ficha interactiva con botones
```

---

## Estructura del proyecto

```
KartaPunto/
├── bot/
│   ├── main.go        # Entry point, config, loop de updates
│   ├── telegram.go    # Handlers de comandos e inline buttons
│   ├── worker.go      # Worker pool, ejecución de Python, ingesta XLSX
│   └── database.go    # SQLite: schema, CRUD, deduplicación
├── scraper/
│   ├── scraper.py     # Scraper de Google Maps con Playwright
│   ├── utils.py       # Helpers: clasificación, user-agents, etc.
│   ├── config.py      # Constantes y configuración
│   └── requirements.txt
├── go.mod
├── go.sum
└── .env               # (no incluido en git — ver paso 4)
```

---

## Licencia

MIT — ver [LICENSE](LICENSE)
