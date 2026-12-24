import { createFileRoute, redirect } from '@tanstack/react-router'

import { RouteBlueprints } from '@/features/route-blueprints'
import { ROLE } from '@/lib/roles'
import { useAuthStore } from '@/stores/auth-store'

export const Route = createFileRoute('/_authenticated/route-blueprints/')({
  beforeLoad: () => {
    const { auth } = useAuthStore.getState()
    if (auth.user?.role !== ROLE.SUPER_ADMIN) throw redirect({ to: '/403' })
  },
  component: RouteBlueprints,
})
