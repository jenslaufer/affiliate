// Backend errors are RFC 9457 problem+json with a stable snake_case `code`.
// openapi-fetch hands the parsed body back as `error`.
export const problemCode = (error) => (typeof error?.code === 'string' ? error.code : 'unknown')

/**
 * Translated message for an API error; unknown codes fall back to errors.unknown.
 * @param {object} error  problem body
 * @param {(key: string) => string} t  vue-i18n t
 * @param {(key: string) => boolean} te  vue-i18n te
 */
export function errorMessage(error, t, te) {
  const key = `errors.${problemCode(error)}`
  return t(te(key) ? key : 'errors.unknown')
}
