export type Portal = 'platform' | 'tenant' | 'site'

const rawPortal = (import.meta.env.VITE_PORTAL as string | undefined) ?? 'tenant'

export const portal: Portal =
  rawPortal === 'platform' ? 'platform' : rawPortal === 'site' ? 'site' : 'tenant'
export const isPlatform = portal === 'platform'
export const isSite = portal === 'site'
export const portalName = isPlatform ? '平台控制台' : isSite ? '站点前台' : '站点运营后台'
export const portalAudience = isPlatform ? 'platform' : isSite ? 'client' : 'admin'
export const brandName = '崇胜AIGC'
