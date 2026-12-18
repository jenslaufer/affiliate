// One place for the e2e addresses. 127.0.0.1 everywhere: it is a secure context and avoids IPv6 surprises.
export const OIDC = 'http://127.0.0.1:9099'
export const ISSUER = `${OIDC}/t/affiliate`
export const API = 'http://127.0.0.1:18181'
export const APP = 'http://127.0.0.1:14173'
export const AUDIENCE = 'affiliate'
export const CLIENT_ID = 'affiliate-e2e'
