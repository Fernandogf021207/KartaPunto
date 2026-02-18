"""
config.py — Constantes y configuración central del scraper.
"""

import os

# --- Scraping Limits ---
MAX_RESULTS_DEFAULT = 50
SCROLL_PAUSE_MIN = 2.0  # segundos mínimo entre interacciones
SCROLL_PAUSE_MAX = 5.0  # segundos máximo entre interacciones
SCROLL_TIMEOUT = 30     # segundos antes de asumir que no hay más resultados
PAGE_LOAD_TIMEOUT = 60000  # ms — timeout para carga de página

# --- Output ---
OUTPUT_DIR = os.environ.get("SCRAPER_OUTPUT_DIR", os.path.join(os.path.sep, "tmp", "scrapes"))

# --- Lead Classification ---
SOCIAL_DOMAINS = [
    "facebook.com",
    "fb.com",
    "instagram.com",
    "linktree",
    "linktr.ee",
    "tiktok.com",
    "twitter.com",
    "x.com",
    "youtube.com",
    "wa.me",
    "whatsapp.com",
]

# --- User-Agent Rotation ---
USER_AGENTS = [
    # Chrome on Windows
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36",
    # Chrome on macOS
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36",
    # Firefox on Windows
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0",
    # Firefox on macOS
    "Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:133.0) Gecko/20100101 Firefox/133.0",
    # Edge on Windows
    "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0",
    # Chrome on Linux
    "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
]

# --- Google Maps URLs ---
GOOGLE_MAPS_SEARCH_URL = "https://www.google.com/maps/search/{query}"

# --- CSV Columns ---
CSV_COLUMNS = [
    "name",
    "address",
    "phone",
    "website",
    "category",
    "rating",
    "reviews_count",
    "google_maps_url",
    "lead_score",
    "lead_label",
]
