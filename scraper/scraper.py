#!/usr/bin/env python3
"""
scraper.py — Google Maps Business Scraper para generación de leads B2B.

Busca negocios en Google Maps, extrae sus datos y clasifica cada lead
según su presencia web (Score 0: tiene web, 1: solo redes, 2: sin web).

Uso:
    python scraper.py --keyword "Restaurantes" --location "Roma Norte, CDMX"
    python scraper.py --keyword "Mecánicos" --location "Narvarte" --max-results 20
    python scraper.py --keyword "Dentistas" --location "Polanco" --output ./resultados.csv
"""

import argparse
import os
import sys
import uuid
from typing import Any

import pandas as pd
from playwright.sync_api import sync_playwright, TimeoutError as PlaywrightTimeout
from playwright_stealth import Stealth

from config import (
    CSV_COLUMNS,
    MAX_RESULTS_DEFAULT,
    OUTPUT_DIR,
    PAGE_LOAD_TIMEOUT,
    SCROLL_PAUSE_MAX,
    SCROLL_PAUSE_MIN,
    SCROLL_TIMEOUT,
)
from utils import (
    build_search_url,
    classify_lead,
    get_random_user_agent,
    human_delay,
    parse_rating,
    parse_review_count,
    sanitize_filename,
)


def parse_args() -> argparse.Namespace:
    """Parsea los argumentos de línea de comandos."""
    parser = argparse.ArgumentParser(
        description="Google Maps Business Scraper — Generación de leads B2B"
    )
    parser.add_argument(
        "--keyword",
        required=True,
        help='Término de búsqueda, ej: "Restaurantes", "Mecánicos"',
    )
    parser.add_argument(
        "--location",
        required=True,
        help='Ubicación, ej: "Roma Norte, CDMX", "Narvarte"',
    )
    parser.add_argument(
        "--max-results",
        type=int,
        default=MAX_RESULTS_DEFAULT,
        help=f"Máximo de resultados a extraer (default: {MAX_RESULTS_DEFAULT})",
    )
    parser.add_argument(
        "--output",
        type=str,
        default=None,
        help="Ruta del archivo CSV de salida (default: auto-generado en OUTPUT_DIR)",
    )
    parser.add_argument(
        "--proxy",
        type=str,
        default=None,
        help="Proxy server (Fase 2), ej: 'http://user:pass@host:port'",
    )
    parser.add_argument(
        "--no-headless",
        action="store_true",
        default=False,
        help="Mostrar ventana del navegador (para debug). Por defecto corre headless.",
    )
    return parser.parse_args()


def scroll_results_panel(page, max_results: int) -> int:
    """Hace scroll en el panel lateral de resultados de Google Maps
    para cargar más negocios via infinite scroll.
    
    Returns:
        Número de resultados encontrados en el panel.
    """
    # El panel de resultados de Google Maps tiene un div scrollable
    # Usamos el selector del feed de resultados
    feed_selector = 'div[role="feed"]'
    
    try:
        page.wait_for_selector(feed_selector, timeout=15000)
    except PlaywrightTimeout:
        print("[WARN] No se encontró el panel de resultados. Verificando si hay resultados...", file=sys.stderr)
        return 0
    
    previous_count = 0
    no_change_count = 0
    max_no_change = 3  # Si no cambia 3 veces seguidas, asumimos que no hay más
    
    while True:
        # Contar resultados actuales
        results = page.locator(f'{feed_selector} > div > div > a[href*="/maps/place/"]').all()
        current_count = len(results)
        
        if current_count >= max_results:
            print(f"[INFO] Alcanzado máximo de resultados solicitados: {current_count}/{max_results}", file=sys.stderr)
            break
        
        if current_count == previous_count:
            no_change_count += 1
            if no_change_count >= max_no_change:
                # Verificar si hay un indicador de "fin de resultados"
                end_of_list = page.locator('p.fontBodyMedium span:has-text("end of results")').count()
                end_of_list_es = page.locator('p.fontBodyMedium span:has-text("final de los resultados")').count()
                if end_of_list > 0 or end_of_list_es > 0 or no_change_count >= 5:
                    print(f"[INFO] No hay más resultados para cargar. Total: {current_count}", file=sys.stderr)
                    break
        else:
            no_change_count = 0
        
        previous_count = current_count
        
        # Scroll dentro del panel de feed
        page.evaluate(
            """(selector) => {
                const feed = document.querySelector(selector);
                if (feed) feed.scrollTop = feed.scrollHeight;
            }""",
            feed_selector,
        )
        
        human_delay(SCROLL_PAUSE_MIN, SCROLL_PAUSE_MAX)
        print(f"[INFO] Resultados cargados: {current_count}...", file=sys.stderr)
    
    return current_count


def extract_listing_urls(page, max_results: int) -> list[str]:
    """Extrae las URLs de cada listing individual del panel de resultados."""
    feed_selector = 'div[role="feed"]'
    links = page.locator(f'{feed_selector} > div > div > a[href*="/maps/place/"]').all()
    
    urls = []
    for link in links[:max_results]:
        href = link.get_attribute("href")
        if href:
            urls.append(href)
    
    return urls


def extract_business_data(page, url: str) -> dict | None:
    """Navega a un listing individual y extrae todos los datos del negocio.
    
    Returns:
        dict con los datos del negocio, o None si falla la extracción.
    """
    try:
        page.goto(url, wait_until="domcontentloaded", timeout=PAGE_LOAD_TIMEOUT)
        human_delay(1.5, 3.0)
        
        # Esperar a que aparezca el nombre del negocio
        page.wait_for_selector('h1', timeout=10000)
    except PlaywrightTimeout:
        print(f"[WARN] Timeout cargando listing: {str(url)[:80]}...", file=sys.stderr)
        return None
    except Exception as e:
        print(f"[WARN] Error cargando listing: {e}", file=sys.stderr)
        return None
    
    data = {
        "name": None,
        "address": None,
        "phone": None,
        "website": None,
        "category": None,
        "rating": None,
        "reviews_count": None,
        "google_maps_url": url,
    }
    
    # --- Nombre ---
    try:
        name_el = page.locator("h1").first
        if name_el.count() > 0:
            data["name"] = name_el.inner_text().strip()
    except Exception:
        pass
    
    # Si no encontramos nombre, no vale la pena seguir
    if not data["name"]:
        return None
    
    # --- Categoría ---
    try:
        # La categoría aparece como un botón justo debajo del nombre
        category_el = page.locator('button[jsaction*="category"]').first
        if category_el.count() > 0:
            data["category"] = category_el.inner_text().strip()
    except Exception:
        pass
    
    # --- Rating y Reviews ---
    try:
        # El rating aparece como texto cerca de las estrellas
        rating_el = page.locator('div.F7nice span[aria-hidden="true"]').first
        if rating_el.count() > 0:
            data["rating"] = parse_rating(rating_el.inner_text().strip())
        
        # Reviews count aparece en un span con el patrón "(N reseñas)" o "(N reviews)"
        reviews_el = page.locator('div.F7nice span[aria-label*="eseña"], div.F7nice span[aria-label*="eview"]').first
        if reviews_el.count() > 0:
            review_text = reviews_el.get_attribute("aria-label") or reviews_el.inner_text()
            data["reviews_count"] = parse_review_count(review_text)
    except Exception:
        pass
    
    # --- Datos de contacto extraídos del panel de información ---
    # Google Maps muestra la info en botones/links con aria-labels descriptivos
    
    # Dirección
    try:
        address_el = page.locator('button[data-item-id="address"]').first
        if address_el.count() > 0:
            raw_address: str = address_el.get_attribute("aria-label") or ""
            if raw_address.startswith("Dirección: "):
                raw_address = raw_address[len("Dirección: "):]
            elif raw_address.startswith("Address: "):
                raw_address = raw_address[len("Address: "):]
            data["address"] = raw_address or None
    except Exception:
        pass
    
    # Website
    try:
        website_el = page.locator('a[data-item-id="authority"]').first
        if website_el.count() > 0:
            data["website"] = website_el.get_attribute("href")
    except Exception:
        pass
    
    # Teléfono
    try:
        phone_el = page.locator('button[data-item-id*="phone:"]').first
        if phone_el.count() > 0:
            phone_label: str = phone_el.get_attribute("aria-label") or ""
            if phone_label:
                # Extraer solo el número del aria-label "Teléfono: +52 55 1234 5678"
                for prefix in ["Teléfono: ", "Phone: ", "Número de teléfono: "]:
                    if phone_label.startswith(prefix):
                        phone_label = phone_label[len(prefix):]
                        break
                data["phone"] = phone_label.strip() or None
    except Exception:
        pass
    
    return data


def scrape_google_maps(
    keyword: str,
    location: str,
    max_results: int = MAX_RESULTS_DEFAULT,
    proxy: str | None = None,
    headless: bool = True,
) -> list[dict]:
    """Función principal de scraping. Busca negocios y extrae sus datos.
    
    Args:
        keyword: Término de búsqueda (ej: "Restaurantes")
        location: Ubicación (ej: "Roma Norte, CDMX")
        max_results: Máximo de resultados
        proxy: Proxy server (opcional)
        headless: Ejecutar sin ventana visible
    
    Returns:
        Lista de dicts con datos de cada negocio + lead score.
    """
    search_url = build_search_url(keyword, location)
    user_agent = get_random_user_agent()
    
    print(f"[INFO] Buscando: '{keyword}' en '{location}'", file=sys.stderr)
    print(f"[INFO] URL: {search_url}", file=sys.stderr)
    print(f"[INFO] Max resultados: {max_results}", file=sys.stderr)
    print(f"[INFO] User-Agent: {user_agent[:50]}...", file=sys.stderr)
    
    businesses = []
    
    stealth = Stealth()
    
    with stealth.use_sync(sync_playwright()) as p:
        # --- Configurar navegador ---
        launch_args: dict[str, Any] = {
            "headless": headless,
            "args": [
                "--disable-blink-features=AutomationControlled",
                "--no-sandbox",
                "--disable-dev-shm-usage",
            ],
        }
        
        if proxy:
            launch_args["proxy"] = {"server": proxy}
        
        browser = p.chromium.launch(**launch_args)
        
        context = browser.new_context(
            user_agent=user_agent,
            viewport={"width": 1920, "height": 1080},
            locale="es-MX",
            timezone_id="America/Mexico_City",
        )
        
        page = context.new_page()
        
        try:
            # --- Paso 1: Navegar a la búsqueda ---
            print("[INFO] Navegando a Google Maps...", file=sys.stderr)
            page.goto(search_url, wait_until="domcontentloaded", timeout=PAGE_LOAD_TIMEOUT)
            human_delay(3.0, 5.0)
            
            # --- Manejar posible popup de consentimiento de cookies ---
            try:
                consent_btn = page.locator('button:has-text("Aceptar todo"), button:has-text("Accept all")').first
                if consent_btn.count() > 0 and consent_btn.is_visible():
                    consent_btn.click()
                    human_delay(1.0, 2.0)
            except Exception:
                pass  # No hay popup de cookies, continuar
            
            # --- Paso 2: Scroll para cargar resultados ---
            print("[INFO] Cargando resultados (scroll)...", file=sys.stderr)
            total_found = scroll_results_panel(page, max_results)
            
            if total_found == 0:
                print("[WARN] No se encontraron resultados para esta búsqueda.", file=sys.stderr)
                return []
            
            # --- Paso 3: Extraer URLs de cada listing ---
            print("[INFO] Extrayendo URLs de listings...", file=sys.stderr)
            listing_urls = extract_listing_urls(page, max_results)
            print(f"[INFO] URLs extraídas: {len(listing_urls)}", file=sys.stderr)
            
            # --- Paso 4: Visitar cada listing y extraer datos ---
            for i, listing_url in enumerate(listing_urls, 1):
                print(f"[INFO] Extrayendo negocio {i}/{len(listing_urls)}...", file=sys.stderr)
                
                biz_data = extract_business_data(page, listing_url)
                
                if biz_data:
                    # Clasificar lead
                    score, label = classify_lead(biz_data.get("website"))
                    biz_data["lead_score"] = score
                    biz_data["lead_label"] = label
                    businesses.append(biz_data)
                    print(
                        f"  -> {biz_data['name']} | Score: {score} ({label})",
                        file=sys.stderr,
                    )
                
                # Delay humano entre listings
                if i < len(listing_urls):
                    human_delay(SCROLL_PAUSE_MIN, SCROLL_PAUSE_MAX)
        
        except Exception as e:
            print(f"[ERROR] Error durante el scraping: {e}", file=sys.stderr)
            raise
        finally:
            context.close()
            browser.close()
    
    return businesses


def save_to_xlsx(businesses: list[dict], output_path: str) -> str:
    """Guarda los resultados en un archivo Excel (.xlsx).
    
    Args:
        businesses: Lista de dicts con datos de negocios.
        output_path: Ruta del archivo .xlsx de salida.
    
    Returns:
        Ruta absoluta del archivo generado.
    """
    df = pd.DataFrame(businesses, columns=CSV_COLUMNS)
    
    # Ordenar por lead_score descendente (leads calientes primero)
    df = df.sort_values("lead_score", ascending=False).reset_index(drop=True)
    
    # Asegurar que el directorio exista
    os.makedirs(os.path.dirname(os.path.abspath(output_path)), exist_ok=True)
    
    # openpyxl maneja Unicode nativamente — sin problemas de encoding
    df.to_excel(output_path, index=False, engine="openpyxl")
    
    return os.path.abspath(output_path)


def main():
    """Punto de entrada principal del scraper."""
    args = parse_args()

    headless = not args.no_headless
    
    # Determinar ruta de salida
    if args.output:
        output_path = args.output
    else:
        os.makedirs(OUTPUT_DIR, exist_ok=True)
        job_id = uuid.uuid4().hex[:8]
        filename = f"{sanitize_filename(args.keyword)}_{sanitize_filename(args.location)}_{job_id}.xlsx"
        output_path = os.path.join(OUTPUT_DIR, filename)
    
    # Ejecutar scraping
    print("=" * 60, file=sys.stderr)
    print(f"🔍 MapScraper Bot — Hito 1", file=sys.stderr)
    print(f"   Keyword:  {args.keyword}", file=sys.stderr)
    print(f"   Location: {args.location}", file=sys.stderr)
    print(f"   Max:      {args.max_results}", file=sys.stderr)
    print(f"   Output:   {output_path}", file=sys.stderr)
    print(f"   Headless: {headless}", file=sys.stderr)
    print(f"   Proxy:    {args.proxy or 'None'}", file=sys.stderr)
    print("=" * 60, file=sys.stderr)
    
    businesses = scrape_google_maps(
        keyword=args.keyword,
        location=args.location,
        max_results=args.max_results,
        proxy=args.proxy,
        headless=headless,
    )
    
    if not businesses:
        print("[WARN] No se obtuvieron resultados. No se genera CSV.", file=sys.stderr)
        sys.exit(1)
    
    # Guardar Excel
    abs_path = save_to_xlsx(businesses, output_path)
    
    # Resumen
    scores = {0: 0, 1: 0, 2: 0}
    for biz in businesses:
        scores[biz.get("lead_score", 0)] += 1
    
    print("\n" + "=" * 60, file=sys.stderr)
    print(f"✅ Scraping completado!", file=sys.stderr)
    print(f"   Total negocios: {len(businesses)}", file=sys.stderr)
    print(f"   🔥 Sin web (Score 2):         {scores[2]}", file=sys.stderr)
    print(f"   🟡 Solo redes (Score 1):       {scores[1]}", file=sys.stderr)
    print(f"   ⚪ Con web propia (Score 0):   {scores[0]}", file=sys.stderr)
    print("=" * 60, file=sys.stderr)
    
    # Imprimir SOLO la ruta del CSV en STDOUT (para que Go la lea)
    print(abs_path)


if __name__ == "__main__":
    main()
