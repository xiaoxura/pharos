import type { HostInfo } from '../types'

type DistroKey =
  | 'debian'
  | 'ubuntu'
  | 'alpine'
  | 'arch'
  | 'centos'
  | 'rocky'
  | 'almalinux'
  | 'fedora'
  | 'rhel'
  | 'suse'
  | 'darwin'
  | 'windows'
  | 'freebsd'
  | 'linux'

function detectDistro(hi?: HostInfo): { key: DistroKey; label: string } | null {
  if (!hi) return null
  const raw = `${hi.platform || ''} ${hi.os || ''}`.toLowerCase().trim()
  if (!raw) return null

  const ver = hi.platform_version ? ` ${hi.platform_version}` : ''
  const arch = hi.arch ? ` (${hi.arch})` : ''
  const buildLabel = (name: string) => `${name}${ver}${arch}`

  if (raw.includes('debian') || raw.includes('raspbian')) {
    return { key: 'debian', label: buildLabel('Debian') }
  }
  if (raw.includes('ubuntu') || raw.includes('pop') || raw.includes('mint')) {
    return { key: 'ubuntu', label: buildLabel('Ubuntu') }
  }
  if (raw.includes('alpine')) {
    return { key: 'alpine', label: buildLabel('Alpine Linux') }
  }
  if (raw.includes('arch') || raw.includes('manjaro') || raw.includes('endeavour')) {
    return { key: 'arch', label: buildLabel('Arch Linux') }
  }
  if (raw.includes('rocky')) {
    return { key: 'rocky', label: buildLabel('Rocky Linux') }
  }
  if (raw.includes('alma')) {
    return { key: 'almalinux', label: buildLabel('AlmaLinux') }
  }
  if (raw.includes('centos')) {
    return { key: 'centos', label: buildLabel('CentOS') }
  }
  if (raw.includes('fedora')) {
    return { key: 'fedora', label: buildLabel('Fedora') }
  }
  if (
    raw.includes('rhel') ||
    raw.includes('redhat') ||
    raw.includes('red hat') ||
    raw.includes('oracle') ||
    raw.includes('amzn') ||
    raw.includes('amazon')
  ) {
    return { key: 'rhel', label: buildLabel(hi.platform ? hi.platform.toUpperCase() : 'RHEL') }
  }
  if (raw.includes('suse') || raw.includes('sles')) {
    return { key: 'suse', label: buildLabel('openSUSE') }
  }
  if (raw.includes('darwin') || raw.includes('mac')) {
    return { key: 'darwin', label: buildLabel('macOS') }
  }
  if (raw.includes('windows') || raw.includes('win')) {
    return { key: 'windows', label: buildLabel('Windows') }
  }
  if (raw.includes('freebsd') || raw.includes('openbsd') || raw.includes('netbsd')) {
    return { key: 'freebsd', label: buildLabel('FreeBSD') }
  }

  const fallbackName = hi.platform
    ? hi.platform.charAt(0).toUpperCase() + hi.platform.slice(1)
    : hi.os || 'Linux'
  return { key: 'linux', label: buildLabel(fallbackName) }
}

interface Props {
  hostInfo?: HostInfo
  className?: string
}

export function DistroIcon({ hostInfo, className = 'w-4 h-4 shrink-0' }: Props) {
  const info = detectDistro(hostInfo)
  if (!info) return null

  return (
    <span title={info.label} aria-label={info.label} className="inline-flex items-center shrink-0">
      <DistroSvg distro={info.key} className={className} />
    </span>
  )
}

function DistroSvg({ distro, className }: { distro: DistroKey; className: string }) {
  switch (distro) {
    case 'debian':
      // Classic Debian open crimson spiral
      return (
        <svg viewBox="0 0 24 24" className={className} fill="none" aria-hidden="true">
          <path
            d="M13.6 14.3c-1.5.2-2.8-.9-2.9-2.4-.1-1.7 1.3-3.1 3-3.1 2.1 0 3.7 1.8 3.6 3.9-.2 2.6-2.4 4.5-5 4.3-3.2-.2-5.5-3-5.3-6.2.3-3.9 3.6-6.8 7.5-6.5 4.3.3 7.6 4.1 7.3 8.4-.2 2.9-1.7 5.5-4.1 7.1"
            stroke="#D70A53"
            strokeWidth="2.15"
            strokeLinecap="round"
          />
        </svg>
      )
    case 'ubuntu':
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <circle cx="12" cy="12" r="10" fill="#E95420" />
          <circle cx="12" cy="12" r="4.6" fill="none" stroke="#fff" strokeWidth="1.7" />
          <circle cx="6.2" cy="12" r="1.7" fill="#fff" />
          <circle cx="14.9" cy="7" r="1.7" fill="#fff" />
          <circle cx="14.9" cy="17" r="1.7" fill="#fff" />
        </svg>
      )
    case 'alpine':
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <polygon points="12,3 22,12 12,21 2,12" fill="#0D597F" />
          <path d="M6.2 14.8 L10.6 9.4 L13.4 12.8 L15.2 10.7 L18.2 14.8 Z" fill="#fff" />
        </svg>
      )
    case 'arch':
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <path
            d="M12 2.4c-.9 2.2-1.5 3.6-2.5 5.7.6.7 1.4 1.4 2.6 2.2-1.3-.5-2.2-1.1-2.9-1.7C7.8 11.5 5.7 15.6 2.5 21c2.9-1.7 5.2-2.7 7.3-3.1-.1-.5-.2-1-.2-1.6 0-1.4 1-2.5 2.3-2.5 1.3 0 2.3 1.1 2.3 2.5 0 .6-.1 1.1-.2 1.6 2.1.4 4.4 1.4 7.5 3.1-1.5-2.8-2.9-5.3-4.2-7.8-.7-.6-1.5-1.3-3-2.1 1.1.3 1.9.7 2.5 1.1C14.8 8.4 13.7 6 12 2.4Z"
            fill="#1793D1"
          />
        </svg>
      )
    case 'centos':
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <rect x="4" y="4" width="7" height="7" rx="1" fill="#9CCD2A" />
          <rect x="13" y="4" width="7" height="7" rx="1" fill="#932279" />
          <rect x="4" y="13" width="7" height="7" rx="1" fill="#262577" />
          <rect x="13" y="13" width="7" height="7" rx="1" fill="#EFA724" />
        </svg>
      )
    case 'rocky':
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <circle cx="12" cy="12" r="9.5" fill="#10B981" />
          <path d="M5.5 17.5 L13.4 9.5 L16.2 12.3 L19.8 8.7 L21 13.5 L15.5 20.5 Z" fill="#064E3B" opacity="0.55" />
          <path d="M6.2 17 L13.4 9.8 L16 12.4 L19.2 9.2" fill="none" stroke="#fff" strokeWidth="1.9" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      )
    case 'almalinux':
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <circle cx="12" cy="6.2" r="3.2" fill="#FF4649" />
          <circle cx="17.5" cy="10.2" r="3.2" fill="#FFD200" />
          <circle cx="15.4" cy="16.7" r="3.2" fill="#00C895" />
          <circle cx="8.6" cy="16.7" r="3.2" fill="#0069DA" />
          <circle cx="6.5" cy="10.2" r="3.2" fill="#FF8A00" />
        </svg>
      )
    case 'fedora':
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <circle cx="12" cy="12" r="9.6" fill="#3C6EB4" />
          <path
            d="M10.2 15.8a2.3 2.3 0 1 1-2.3-2.3h4.6V9.8a2.3 2.3 0 1 1 2.3 2.3h-4.6v3.7Z"
            fill="none"
            stroke="#fff"
            strokeWidth="2"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      )
    case 'rhel':
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <ellipse cx="12" cy="15.5" rx="9.5" ry="3.6" fill="#EE0000" />
          <path d="M6.2 14.5 C6.8 9.2 9.1 7 12.6 7 C15.8 7 17.2 9.5 17.8 14.5 Z" fill="#CC0000" />
          <path d="M6.3 13.4 Q12 15.2 17.7 13.4" fill="none" stroke="#18181b" strokeWidth="1.6" />
        </svg>
      )
    case 'suse':
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <circle cx="12" cy="12" r="9.5" fill="#73BA25" />
          <circle cx="14.6" cy="9.8" r="2" fill="#fff" />
          <circle cx="15" cy="9.8" r="0.9" fill="#18181b" />
          <path d="M6.5 14.5 C8.5 12 12.5 12.2 16.8 14.2" fill="none" stroke="#fff" strokeWidth="1.8" strokeLinecap="round" />
        </svg>
      )
    case 'darwin':
      return (
        <svg viewBox="0 0 24 24" className={`${className} ph-text-2`} fill="currentColor" aria-hidden="true">
          <path d="M16.6 12.7c0-2.1 1.7-3.2 1.8-3.2-1-1.4-2.5-1.6-3-1.7-1.3-.1-2.5.8-3.2.8-.7 0-1.7-.8-2.8-.7-1.4 0-2.7.8-3.5 2.1-1.5 2.6-.4 6.4 1.1 8.5.7 1 1.6 2.2 2.7 2.1 1.1 0 1.5-.7 2.8-.7 1.3 0 1.7.7 2.8.7 1.2 0 1.9-1 2.6-2.1.8-1.2 1.2-2.4 1.2-2.5-.1 0-2.5-1-2.5-3.3ZM14.4 6.4c.6-.7 1-1.7.9-2.7-.9 0-1.9.6-2.5 1.3-.5.6-1 1.6-.9 2.6 1 .1 1.9-.5 2.5-1.2Z" />
        </svg>
      )
    case 'windows':
      return (
        <svg viewBox="0 0 24 24" className={className} fill="#00A4EF" aria-hidden="true">
          <rect x="3" y="3" width="8.2" height="8.2" rx="1" />
          <rect x="12.8" y="3" width="8.2" height="8.2" rx="1" />
          <rect x="3" y="12.8" width="8.2" height="8.2" rx="1" />
          <rect x="12.8" y="12.8" width="8.2" height="8.2" rx="1" />
        </svg>
      )
    case 'freebsd':
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <circle cx="12" cy="13" r="8" fill="#AB2B28" />
          <path d="M5 9 L3.2 4.5 L8.4 6.8 Z" fill="#AB2B28" />
          <path d="M19 9 L20.8 4.5 L15.6 6.8 Z" fill="#AB2B28" />
        </svg>
      )
    case 'linux':
    default:
      return (
        <svg viewBox="0 0 24 24" className={className} aria-hidden="true">
          <ellipse cx="12" cy="13.5" rx="6" ry="7.2" fill="#27272A" />
          <circle cx="12" cy="7.2" r="4.2" fill="#27272A" />
          <ellipse cx="12" cy="14.5" rx="3.7" ry="4.8" fill="#F4F4F5" />
          <circle cx="10.6" cy="6.8" r="0.9" fill="#fff" />
          <circle cx="13.4" cy="6.8" r="0.9" fill="#fff" />
          <polygon points="12,7.8 10.3,9.2 13.7,9.2" fill="#F59E0B" />
          <ellipse cx="9" cy="20.4" rx="2.1" ry="1.1" fill="#F59E0B" />
          <ellipse cx="15" cy="20.4" rx="2.1" ry="1.1" fill="#F59E0B" />
        </svg>
      )
  }
}
