import { createRouter, createWebHistory } from 'vue-router'
import { useAuthStore } from '../stores/auth.js'
import { useMeStore } from '../stores/me.js'
import { setPendingTarget } from './pending.js'

// Route meta: { public } needs no login, { admin } needs is_admin,
// { partner, statuses } needs a partner whose status is in `statuses`.
export const routes = [
  { path: '/', component: () => import('../views/public/LandingView.vue'), meta: { public: true } },
  { path: '/terms', component: () => import('../views/public/TermsView.vue'), meta: { public: true } },
  { path: '/callback', component: () => import('../views/public/CallbackView.vue'), meta: { public: true } },
  { path: '/error', component: () => import('../views/public/ErrorView.vue'), meta: { public: true } },
  { path: '/p/:slug', name: 'ProductPartnerView', component: () => import('../views/public/ProductPartnerView.vue'), meta: { public: true } },
  { path: '/apply', component: () => import('../views/partner/ApplyView.vue'), meta: { partner: true, statuses: ['none'] } },
  {
    path: '/status',
    component: () => import('../views/partner/StatusView.vue'),
    meta: { partner: true, statuses: ['applied', 'rejected', 'suspended'] },
  },
  {
    path: '/',
    component: () => import('../views/partner/PartnerShell.vue'),
    meta: { partner: true, statuses: ['active'] },
    children: [
      { path: 'dashboard', component: () => import('../views/partner/DashboardView.vue') },
      { path: 'links', component: () => import('../views/partner/LinksView.vue') },
      { path: 'ledger', component: () => import('../views/partner/LedgerView.vue') },
      { path: 'payouts', component: () => import('../views/partner/PayoutsView.vue') },
      { path: 'payouts/:id', component: () => import('../views/partner/PayoutDetailView.vue') },
      { path: 'settings', component: () => import('../views/partner/SettingsView.vue') },
    ],
  },
  {
    path: '/admin',
    component: () => import('../views/admin/AdminShell.vue'),
    meta: { admin: true },
    redirect: '/admin/overview',
    children: [
      { path: 'overview', component: () => import('../views/admin/OverviewView.vue') },
      { path: 'programs', component: () => import('../views/admin/ProgramsView.vue') },
      { path: 'partners', component: () => import('../views/admin/PartnersView.vue') },
      { path: 'partners/:id', component: () => import('../views/admin/PartnerDetailView.vue') },
      { path: 'referrals', component: () => import('../views/admin/ReferralsView.vue') },
      { path: 'misses', component: () => import('../views/admin/MissesView.vue') },
      { path: 'products', component: () => import('../views/admin/ProductsView.vue') },
      { path: 'products/new', component: () => import('../views/admin/ProductDetailView.vue') },
      { path: 'products/:id', component: () => import('../views/admin/ProductDetailView.vue') },
      { path: 'issuers', component: () => import('../views/admin/IssuersView.vue') },
      { path: 'ledger', component: () => import('../views/admin/LedgerView.vue') },
      { path: 'payouts', component: () => import('../views/admin/PayoutsView.vue') },
      { path: 'payout-run', component: () => import('../views/admin/PayoutRunView.vue') },
    ],
  },
  { path: '/:pathMatch(.*)*', component: () => import('../views/public/NotFoundView.vue'), meta: { public: true } },
]

// Where a partner status belongs when the route does not accept it.
const HOME_OF_STATUS = { none: '/apply', applied: '/status', rejected: '/status', suspended: '/status', active: '/dashboard' }

/** Redirect target, or undefined to let the navigation through. */
export function redirectFor(meta, { isAdmin, status }) {
  if (meta.admin) return isAdmin ? undefined : '/'
  if (meta.partner && !meta.statuses.includes(status)) return HOME_OF_STATUS[status]
}

export function installGuard(router) {
  router.beforeEach(async (to) => {
    if (to.meta.public) return true
    const auth = useAuthStore()
    if (!auth.isLoggedIn) {
      auth.login(to.fullPath)
      return false
    }
    const me = useMeStore()
    if (!me.me) {
      setPendingTarget(to.fullPath)
      try {
        await me.load()
      } catch {
        if (!auth.isLoggedIn) return false // a final 401: the login redirect is under way
        // A blank page helps nobody: show the failure with a retry for this target.
        return { path: '/error', query: { to: to.fullPath }, replace: true }
      } finally {
        setPendingTarget(null)
      }
    }
    return redirectFor(to.meta, { isAdmin: me.isAdmin, status: me.partnerStatus }) ?? true
  })
}

export const router = createRouter({ history: createWebHistory(), routes })
installGuard(router)
