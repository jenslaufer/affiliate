// The program (tenant) the browser's host resolves to. The SPA reads its public
// settings once at startup from GET /v1/program: the OIDC client to sign in at,
// the terms version, and the branding (colours + font). oidc.js and the views
// read the cached value; main.js applies the branding before mount.
//
// No build-time VITE_OIDC_* for a live program any more — those env vars are only
// the dev fallback when the backend is unreachable (e.g. `vite dev` alone).
import { textOnColor } from './utils/brand.js'

const HEX = /^#[0-9a-f]{6}$/i

// Only fonts self-hosted in the web image (style.css @font-face + public/fonts).
// A program's branding.font is a key here; an unknown key falls back to system.
export const FONT_STACKS = {
  system: 'ui-sans-serif, system-ui, -apple-system, "Segoe UI", Roboto, sans-serif',
  fredoka: '"Fredoka", ui-sans-serif, system-ui, -apple-system, "Segoe UI", Roboto, sans-serif',
}

let current = null

/** The loaded program, or null before loadProgram() resolves. */
export const getProgram = () => current

// Dev fallback: a program shaped from VITE_* so `vite dev` works without a backend.
const devFallback = () => ({
  slug: import.meta.env.VITE_PROGRAM_SLUG ?? 'dev',
  name: import.meta.env.VITE_PROGRAM_NAME ?? 'Affiliate',
  oidc: {
    issuer: import.meta.env.VITE_OIDC_ISSUER_URL ?? '',
    client_id: import.meta.env.VITE_OIDC_CLIENT_ID ?? '',
    audience: import.meta.env.VITE_OIDC_AUDIENCE ?? '',
  },
  terms_version: import.meta.env.VITE_TERMS_VERSION ?? '',
  branding: { font: 'system' },
})

/** OIDC settings for oidc.js: the loaded program's, else the dev fallback. */
export function programOidc() {
  const oidc = current?.oidc
  const src = oidc?.issuer && oidc?.client_id ? oidc : devFallback().oidc
  return { issuer: (src.issuer ?? '').replace(/\/$/, ''), clientId: src.client_id ?? '', audience: src.audience ?? '' }
}

/**
 * Sets the role tokens from a program's branding via CSSOM (no inline <style>, so
 * the CSP style-src 'self' holds). Only the four tokens the issue names plus the
 * two that keep them legible (on-primary, link). A token is set only when its
 * colour is a valid #RRGGBB, so an absent colour keeps the light/dark default.
 */
export function applyBranding(branding = current?.branding, root = document.documentElement) {
  if (!branding) return
  const style = root.style
  if (HEX.test(branding.primary_color ?? '')) {
    style.setProperty('--color-primary', branding.primary_color)
    style.setProperty('--color-on-primary', textOnColor(branding.primary_color))
    style.setProperty('--color-link', branding.primary_color)
  }
  if (HEX.test(branding.background_color ?? '')) style.setProperty('--color-bg', branding.background_color)
  if (HEX.test(branding.text_color ?? '')) style.setProperty('--color-text', branding.text_color)
  style.setProperty('--font-sans', FONT_STACKS[branding.font] ?? FONT_STACKS.system)
}

/**
 * Loads the program for this host and applies its branding. A failed or non-OK
 * fetch falls back to the dev program, so local `vite dev` still boots.
 */
export async function loadProgram(fetchFn = globalThis.fetch) {
  const base = import.meta.env.VITE_API_BASE ?? ''
  try {
    const res = await fetchFn(`${base}/v1/program`)
    current = res.ok ? await res.json() : devFallback()
  } catch {
    current = devFallback()
  }
  applyBranding()
  return current
}
