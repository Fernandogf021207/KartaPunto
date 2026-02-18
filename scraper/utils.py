"""
utils.py — Funciones auxiliares del scraper.
"""

import random
import re
import time
from urllib.parse import urlparse

from config import SOCIAL_DOMAINS, USER_AGENTS


def get_random_user_agent() -> str:
    """Retorna un User-Agent aleatorio de la lista configurada."""
    return random.choice(USER_AGENTS)


def human_delay(min_s: float = 2.0, max_s: float = 5.0) -> None:
    """Simula un delay humano aleatorio entre acciones."""
    delay = random.uniform(min_s, max_s)
    time.sleep(delay)


def extract_domain(url: str) -> str:
    """Extrae el dominio base de una URL.
    
    Ejemplo: 'https://www.facebook.com/mi-negocio' -> 'facebook.com'
    """
    try:
        parsed = urlparse(url if "://" in url else f"https://{url}")
        domain = parsed.netloc.lower()
        # Eliminar 'www.' del inicio
        if domain.startswith("www."):
            domain = domain[4:]
        return domain
    except Exception:
        return url.lower()


def classify_lead(website: str | None) -> tuple[int, str]:
    """Clasifica un lead según su presencia web.
    
    Returns:
        tuple: (score, label)
            - (0, "Tiene web propia")     — Baja prioridad
            - (1, "Solo redes sociales")  — Lead Tibio
            - (2, "Sin sitio web")        — Lead Caliente 🔥
    """
    if not website or website.strip() == "":
        return 2, "Sin sitio web 🔥"
    
    domain = extract_domain(website)
    if any(social in domain for social in SOCIAL_DOMAINS):
        return 1, "Solo redes sociales"
    
    return 0, "Tiene web propia"


def sanitize_filename(text: str) -> str:
    """Limpia un texto para usarlo como nombre de archivo."""
    # Reemplazar caracteres no válidos con guión bajo
    sanitized = re.sub(r'[<>:"/\\|?*\s]+', "_", text)
    # Eliminar guiones bajos duplicados
    sanitized = re.sub(r"_+", "_", sanitized)
    # Eliminar guiones bajos al inicio/final
    return sanitized.strip("_").lower()


def build_search_url(keyword: str, location: str) -> str:
    """Construye la URL de búsqueda de Google Maps.
    
    Ejemplo: build_search_url("Pizzería", "Roma Norte, CDMX")
    -> "https://www.google.com/maps/search/Pizzería+Roma+Norte,+CDMX"
    """
    query = f"{keyword} {location}".replace(" ", "+")
    return f"https://www.google.com/maps/search/{query}"


def parse_review_count(text: str) -> int | None:
    """Extrae el número de reseñas de un texto como '(1,234)', '1.234 reseñas', etc."""
    if not text:
        return None
    # Extraer solo la primera secuencia de dígitos (ignora separadores y texto extra)
    match = re.search(r"\d[\d,.]*", text)
    if not match:
        return None
    # Limpiar separadores de miles (comas y puntos) del número encontrado
    number_str = re.sub(r"[,.]", "", match.group())
    try:
        return int(number_str)
    except ValueError:
        return None


def parse_rating(text: str) -> float | None:
    """Extrae el rating de un texto como '4.5' o '4,5'."""
    if not text:
        return None
    cleaned = text.replace(",", ".")
    try:
        return float(cleaned)
    except ValueError:
        return None
