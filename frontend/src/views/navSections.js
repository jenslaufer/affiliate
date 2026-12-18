// Sidebar sections of the two areas. An admin who is also a partner sees both.
import { ChartBarIcon, LinkIcon, QueueListIcon, BanknotesIcon, HomeIcon, UsersIcon, UserPlusIcon, ExclamationTriangleIcon, CubeIcon, BuildingOfficeIcon, BookOpenIcon, CreditCardIcon, RectangleStackIcon } from '@heroicons/vue/24/outline'

const partnerSection = {
  key: 'partner',
  items: [
    { key: 'dashboard', to: '/dashboard', icon: ChartBarIcon },
    { key: 'links', to: '/links', icon: LinkIcon },
    { key: 'ledger', to: '/ledger', icon: QueueListIcon },
    { key: 'payouts', to: '/payouts', icon: BanknotesIcon },
  ],
}

const adminSection = {
  key: 'admin',
  items: [
    { key: 'overview', to: '/admin/overview', icon: HomeIcon },
    { key: 'programs', to: '/admin/programs', icon: RectangleStackIcon },
    { key: 'partners', to: '/admin/partners', icon: UsersIcon },
    { key: 'referrals', to: '/admin/referrals', icon: UserPlusIcon },
    { key: 'misses', to: '/admin/misses', icon: ExclamationTriangleIcon },
    { key: 'products', to: '/admin/products', icon: CubeIcon },
    { key: 'issuers', to: '/admin/issuers', icon: BuildingOfficeIcon },
    { key: 'adminLedger', to: '/admin/ledger', icon: BookOpenIcon },
    { key: 'adminPayouts', to: '/admin/payouts', icon: CreditCardIcon },
  ],
}

/** @param {{isAdmin: boolean}} me */
export const partnerSections = (me) => [partnerSection, ...(me.isAdmin ? [adminSection] : [])]

/** @param {{partnerStatus: string}} me */
export const adminSections = (me) => [adminSection, ...(me.partnerStatus === 'active' ? [partnerSection] : [])]
