import { Globe } from 'lucide-react'
import { normalizeRegionCode, regionName } from '../utils/regions'

const FLAG_CLS = 'w-4 h-3 rounded-[2px] shrink-0 ring-1 ring-black/10'

// Horizontal 3-band flags (top, middle, bottom)
const H3_FLAGS: Record<string, [string, string, string]> = {
  DE: ['#18181b', '#dd0000', '#ffce00'],
  NL: ['#ae1c28', '#ffffff', '#21468b'],
  LU: ['#ea141d', '#ffffff', '#51adfb'],
  RU: ['#ffffff', '#0039a6', '#d52b1e'],
  AT: ['#ed2939', '#ffffff', '#ed2939'],
  HU: ['#ce2939', '#ffffff', '#477050'],
  BG: ['#ffffff', '#00966e', '#d62612'],
  EE: ['#0072ce', '#18181b', '#ffffff'],
  LT: ['#fdb913', '#006a44', '#c1272d'],
  LV: ['#9e3039', '#ffffff', '#9e3039'],
  AM: ['#d90012', '#0033a0', '#f2a800'],
  EG: ['#ce1126', '#ffffff', '#18181b'],
  AR: ['#74acdf', '#ffffff', '#74acdf'],
  CO: ['#fcd116', '#003893', '#ce1126'],
  RS: ['#c6363c', '#0c4076', '#ffffff'],
  HR: ['#ff0000', '#ffffff', '#171796'],
  SI: ['#ffffff', '#005da4', '#ed1c24'],
  SK: ['#ffffff', '#0b4ea2', '#ee1c25'],
  UZ: ['#1eb53a', '#ffffff', '#0099b5'],
  AZ: ['#00b5e2', '#ef3340', '#509e2f'],
}

// Vertical 3-band flags (left, middle, right)
const V3_FLAGS: Record<string, [string, string, string]> = {
  FR: ['#002395', '#ffffff', '#ed2939'],
  IT: ['#009246', '#ffffff', '#ce2b37'],
  BE: ['#18181b', '#fae042', '#ed2939'],
  IE: ['#169b62', '#ffffff', '#ff883e'],
  RO: ['#002b7f', '#fcd116', '#ce1126'],
  MD: ['#0046ae', '#ffd200', '#cc092f'],
  MX: ['#006847', '#ffffff', '#ce1126'],
  PE: ['#d91023', '#ffffff', '#d91023'],
  NG: ['#008751', '#ffffff', '#008751'],
  MN: ['#da2032', '#0066b3', '#da2032'],
}

// Horizontal 2-band flags (top, bottom)
const H2_FLAGS: Record<string, [string, string]> = {
  PL: ['#ffffff', '#dc143c'],
  ID: ['#ff0000', '#ffffff'],
  UA: ['#0057b7', '#ffd700'],
}

// Nordic cross flags (bg, cross, innerCross?)
const NORDIC_FLAGS: Record<string, [string, string, string?]> = {
  SE: ['#006aa7', '#fecc00'],
  FI: ['#ffffff', '#003580'],
  DK: ['#c8102e', '#ffffff'],
  NO: ['#ba0c2f', '#ffffff', '#00205b'],
  IS: ['#02529c', '#ffffff', '#dc1e35'],
}

export function FlagSvg({ code, className = FLAG_CLS }: { code: string; className?: string }) {
  if (H3_FLAGS[code]) {
    const [c1, c2, c3] = H3_FLAGS[code]
    return (
      <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
        <rect width="24" height="5.34" fill={c1} />
        <rect y="5.33" width="24" height="5.34" fill={c2} />
        <rect y="10.66" width="24" height="5.34" fill={c3} />
      </svg>
    )
  }
  if (V3_FLAGS[code]) {
    const [c1, c2, c3] = V3_FLAGS[code]
    return (
      <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
        <rect width="8" height="16" fill={c1} />
        <rect x="8" width="8" height="16" fill={c2} />
        <rect x="16" width="8" height="16" fill={c3} />
      </svg>
    )
  }
  if (H2_FLAGS[code]) {
    const [c1, c2] = H2_FLAGS[code]
    return (
      <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
        <rect width="24" height="8" fill={c1} />
        <rect y="8" width="24" height="8" fill={c2} />
      </svg>
    )
  }
  if (NORDIC_FLAGS[code]) {
    const [bg, cross, inner] = NORDIC_FLAGS[code]
    return (
      <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
        <rect width="24" height="16" fill={bg} />
        <rect x="6.5" width="3.8" height="16" fill={cross} />
        <rect y="6.1" width="24" height="3.8" fill={cross} />
        {inner && (
          <>
            <rect x="7.5" width="1.8" height="16" fill={inner} />
            <rect y="7.1" width="24" height="1.8" fill={inner} />
          </>
        )}
      </svg>
    )
  }

  switch (code) {
    case 'JP':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#fff" />
          <circle cx="12" cy="8" r="4.5" fill="#bc002d" />
        </svg>
      )
    case 'CN':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#de2910" />
          <polygon
            points="5,2.4 5.7,4.5 7.9,4.5 6.1,5.8 6.8,7.9 5,6.6 3.2,7.9 3.9,5.8 2.1,4.5 4.3,4.5"
            fill="#ffde00"
          />
          <circle cx="9.6" cy="2.6" r="0.7" fill="#ffde00" />
          <circle cx="11" cy="4.2" r="0.7" fill="#ffde00" />
          <circle cx="11" cy="6.2" r="0.7" fill="#ffde00" />
          <circle cx="9.6" cy="7.8" r="0.7" fill="#ffde00" />
        </svg>
      )
    case 'HK':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#de2910" />
          <g fill="#fff" transform="translate(12,8)">
            <ellipse cx="0" cy="-3.2" rx="1.2" ry="2.4" />
            <ellipse cx="0" cy="-3.2" rx="1.2" ry="2.4" transform="rotate(72)" />
            <ellipse cx="0" cy="-3.2" rx="1.2" ry="2.4" transform="rotate(144)" />
            <ellipse cx="0" cy="-3.2" rx="1.2" ry="2.4" transform="rotate(216)" />
            <ellipse cx="0" cy="-3.2" rx="1.2" ry="2.4" transform="rotate(288)" />
          </g>
        </svg>
      )
    case 'MO':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#00785e" />
          <circle cx="12" cy="8.8" r="3.2" fill="#fff" />
          <circle cx="12" cy="3.6" r="0.9" fill="#ffde00" />
          <circle cx="9.2" cy="4.6" r="0.6" fill="#ffde00" />
          <circle cx="14.8" cy="4.6" r="0.6" fill="#ffde00" />
        </svg>
      )
    case 'TW':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#fe0000" />
          <rect width="12" height="8.5" fill="#000095" />
          <circle cx="6" cy="4.25" r="2.1" fill="#fff" />
        </svg>
      )
    case 'US':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#fff" />
          <rect y="0" width="24" height="1.5" fill="#b22234" />
          <rect y="3" width="24" height="1.5" fill="#b22234" />
          <rect y="6" width="24" height="1.5" fill="#b22234" />
          <rect y="9" width="24" height="1.5" fill="#b22234" />
          <rect y="12" width="24" height="1.5" fill="#b22234" />
          <rect y="14.5" width="24" height="1.5" fill="#b22234" />
          <rect width="10.5" height="9" fill="#3c3b6e" />
        </svg>
      )
    case 'SG':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="8" fill="#ef3340" />
          <rect y="8" width="24" height="8" fill="#fff" />
          <circle cx="5.2" cy="4" r="2.3" fill="#fff" />
          <circle cx="6.2" cy="4" r="2" fill="#ef3340" />
          <circle cx="8" cy="3" r="0.5" fill="#fff" />
          <circle cx="9.2" cy="4" r="0.5" fill="#fff" />
          <circle cx="8" cy="5.2" r="0.5" fill="#fff" />
        </svg>
      )
    case 'KR':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#fff" />
          <path
            d="M12 4.2 A3.8 3.8 0 0 1 12 11.8 A1.9 1.9 0 0 1 12 8 A1.9 1.9 0 0 0 12 4.2 Z"
            fill="#cd2e3a"
          />
          <path
            d="M12 11.8 A3.8 3.8 0 0 1 12 4.2 A1.9 1.9 0 0 1 12 8 A1.9 1.9 0 0 0 12 11.8 Z"
            fill="#0047a0"
          />
        </svg>
      )
    case 'GB':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#012169" />
          <path d="M0 0 L24 16 M24 0 L0 16" stroke="#fff" strokeWidth="3" />
          <path d="M0 0 L24 16 M24 0 L0 16" stroke="#c8102e" strokeWidth="1.4" />
          <path d="M12 0 V16 M0 8 H24" stroke="#fff" strokeWidth="4.6" />
          <path d="M12 0 V16 M0 8 H24" stroke="#c8102e" strokeWidth="2.6" />
        </svg>
      )
    case 'CA':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="6" height="16" fill="#ff0000" />
          <rect x="6" width="12" height="16" fill="#fff" />
          <rect x="18" width="6" height="16" fill="#ff0000" />
          <polygon
            points="12,3.5 13.4,7.2 15.5,6.8 14,9.5 14.8,10.8 12.6,10.5 12.6,12.8 11.4,12.8 11.4,10.5 9.2,10.8 10,9.5 8.5,6.8 10.6,7.2"
            fill="#ff0000"
          />
        </svg>
      )
    case 'AU':
    case 'NZ':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#00008b" />
          <path d="M0 0 L10 8 M10 0 L0 8" stroke="#fff" strokeWidth="1.4" />
          <path d="M5 0 V8 M0 4 H10" stroke="#fff" strokeWidth="2.2" />
          <path d="M5 0 V8 M0 4 H10" stroke="#c8102e" strokeWidth="1.2" />
          <circle cx="18" cy="4.2" r="1.1" fill={code === 'NZ' ? '#cc142b' : '#fff'} />
          <circle cx="20.4" cy="7.8" r="1" fill={code === 'NZ' ? '#cc142b' : '#fff'} />
          <circle cx="15.8" cy="7.8" r="1" fill={code === 'NZ' ? '#cc142b' : '#fff'} />
          <circle cx="18" cy="12" r="1.2" fill={code === 'NZ' ? '#cc142b' : '#fff'} />
        </svg>
      )
    case 'CH':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#da291c" />
          <rect x="10.3" y="3.5" width="3.4" height="9" fill="#fff" />
          <rect x="7.5" y="6.3" width="9" height="3.4" fill="#fff" />
        </svg>
      )
    case 'TR':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#e30a17" />
          <circle cx="9.5" cy="8" r="3.8" fill="#fff" />
          <circle cx="10.8" cy="8" r="3" fill="#e30a17" />
          <circle cx="14.5" cy="8" r="1.2" fill="#fff" />
        </svg>
      )
    case 'IN':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="5.33" fill="#ff9933" />
          <rect y="5.33" width="24" height="5.34" fill="#fff" />
          <rect y="10.67" width="24" height="5.33" fill="#138808" />
          <circle cx="12" cy="8" r="1.8" fill="none" stroke="#000080" strokeWidth="0.9" />
        </svg>
      )
    case 'BR':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#009c3b" />
          <polygon points="12,2 21.5,8 12,14 2.5,8" fill="#ffdf00" />
          <circle cx="12" cy="8" r="3.2" fill="#002776" />
        </svg>
      )
    case 'ES':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="4" fill="#aa151b" />
          <rect y="4" width="24" height="8" fill="#f1bf00" />
          <rect y="12" width="24" height="4" fill="#aa151b" />
        </svg>
      )
    case 'PT':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="9.5" height="16" fill="#006600" />
          <rect x="9.5" width="14.5" height="16" fill="#ff0000" />
          <circle cx="9.5" cy="8" r="2.6" fill="#ffcc00" />
        </svg>
      )
    case 'VN':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#da251d" />
          <polygon
            points="12,3.4 13.1,6.9 16.8,6.9 13.8,9 14.9,12.5 12,10.3 9.1,12.5 10.2,9 7.2,6.9 10.9,6.9"
            fill="#ffff00"
          />
        </svg>
      )
    case 'TH':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#a51931" />
          <rect y="2.6" width="24" height="10.8" fill="#fff" />
          <rect y="5.2" width="24" height="5.6" fill="#2d2a4a" />
        </svg>
      )
    case 'MY':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#fff" />
          <rect y="0" width="24" height="2" fill="#cc0001" />
          <rect y="4" width="24" height="2" fill="#cc0001" />
          <rect y="8" width="24" height="2" fill="#cc0001" />
          <rect y="12" width="24" height="2" fill="#cc0001" />
          <rect width="12" height="9" fill="#010066" />
          <circle cx="5.2" cy="4.5" r="2.4" fill="#ffcc00" />
          <circle cx="6.2" cy="4.5" r="2" fill="#010066" />
        </svg>
      )
    case 'PH':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="8" fill="#0038a8" />
          <rect y="8" width="24" height="8" fill="#ce1126" />
          <polygon points="0,0 10,8 0,16" fill="#fff" />
          <circle cx="3.5" cy="8" r="1.6" fill="#fcd116" />
        </svg>
      )
    case 'KH':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="4" fill="#032ea1" />
          <rect y="4" width="24" height="8" fill="#e00025" />
          <rect y="12" width="24" height="4" fill="#032ea1" />
          <rect x="8.5" y="6.2" width="7" height="3.8" fill="#fff" />
        </svg>
      )
    case 'CZ':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="8" fill="#fff" />
          <rect y="8" width="24" height="8" fill="#d7141a" />
          <polygon points="0,0 11,8 0,16" fill="#11457e" />
        </svg>
      )
    case 'GR':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#0d5eaf" />
          <rect y="2" width="24" height="1.8" fill="#fff" />
          <rect y="5.6" width="24" height="1.8" fill="#fff" />
          <rect y="9.2" width="24" height="1.8" fill="#fff" />
          <rect y="12.8" width="24" height="1.8" fill="#fff" />
          <rect width="9" height="9" fill="#0d5eaf" />
          <rect x="3.7" width="1.6" height="9" fill="#fff" />
          <rect y="3.7" width="9" height="1.6" fill="#fff" />
        </svg>
      )
    case 'AE':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="5.33" fill="#00732f" />
          <rect y="5.33" width="24" height="5.34" fill="#fff" />
          <rect y="10.67" width="24" height="5.33" fill="#18181b" />
          <rect width="6" height="16" fill="#ff0000" />
        </svg>
      )
    case 'KW':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="5.33" fill="#007a3d" />
          <rect y="5.33" width="24" height="5.34" fill="#fff" />
          <rect y="10.67" width="24" height="5.33" fill="#ce1126" />
          <polygon points="0,0 6,5.33 6,10.67 0,16" fill="#18181b" />
        </svg>
      )
    case 'OM':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="5.33" fill="#fff" />
          <rect y="5.33" width="24" height="5.34" fill="#db161b" />
          <rect y="10.67" width="24" height="5.33" fill="#008000" />
          <rect width="6.5" height="16" fill="#db161b" />
        </svg>
      )
    case 'SA':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#006c35" />
          <rect x="5" y="6.5" width="14" height="1.5" rx="0.7" fill="#fff" />
          <rect x="7" y="9.8" width="10" height="1" rx="0.5" fill="#fff" />
        </svg>
      )
    case 'IL':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#fff" />
          <rect y="1.8" width="24" height="2" fill="#0038b8" />
          <rect y="12.2" width="24" height="2" fill="#0038b8" />
          <polygon points="12,5 14.6,9.5 9.4,9.5" fill="none" stroke="#0038b8" strokeWidth="0.9" />
          <polygon points="12,11 14.6,6.5 9.4,6.5" fill="none" stroke="#0038b8" strokeWidth="0.9" />
        </svg>
      )
    case 'QA':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#8d1b3d" />
          <polygon points="0,0 7,0 9,2 7,4 9,6 7,8 9,10 7,12 9,14 7,16 0,16" fill="#fff" />
        </svg>
      )
    case 'BH':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#ce1126" />
          <polygon points="0,0 7,0 9.5,2 7,4 9.5,6 7,8 9.5,10 7,12 9.5,14 7,16 0,16" fill="#fff" />
        </svg>
      )
    case 'CL':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="8" fill="#fff" />
          <rect y="8" width="24" height="8" fill="#d52b1e" />
          <rect width="8" height="8" fill="#0039a6" />
          <circle cx="4" cy="4" r="1.4" fill="#fff" />
        </svg>
      )
    case 'PA':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#fff" />
          <rect x="12" width="12" height="8" fill="#d21034" />
          <rect y="8" width="12" height="8" fill="#005293" />
          <circle cx="6" cy="4" r="1.4" fill="#005293" />
          <circle cx="18" cy="12" r="1.4" fill="#d21034" />
        </svg>
      )
    case 'ZA':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="8" fill="#e03c31" />
          <rect y="8" width="24" height="8" fill="#001489" />
          <path d="M0 0 L10 8 L0 16" fill="#18181b" />
          <path d="M0 1 L9.5 8 H24 M0 15 L9.5 8" fill="none" stroke="#007749" strokeWidth="3" />
        </svg>
      )
    case 'KE':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="4.8" fill="#18181b" />
          <rect y="5.6" width="24" height="4.8" fill="#bb0000" />
          <rect y="11.2" width="24" height="4.8" fill="#006600" />
          <ellipse cx="12" cy="8" rx="2" ry="3.2" fill="#bb0000" stroke="#fff" strokeWidth="0.6" />
        </svg>
      )
    case 'MA':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#c1272d" />
          <polygon
            points="12,4.5 13.8,10.5 8.8,6.8 15.2,6.8 10.2,10.5"
            fill="none"
            stroke="#006233"
            strokeWidth="1"
          />
        </svg>
      )
    case 'PK':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="6" height="16" fill="#fff" />
          <rect x="6" width="18" height="16" fill="#01411c" />
          <circle cx="14.5" cy="8" r="3.4" fill="#fff" />
          <circle cx="15.8" cy="7.4" r="2.8" fill="#01411c" />
        </svg>
      )
    case 'BD':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#006a4e" />
          <circle cx="10.8" cy="8" r="4" fill="#f42a41" />
        </svg>
      )
    case 'LK':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#ffbe29" />
          <rect x="1.5" y="1.5" width="3.5" height="13" fill="#00534e" />
          <rect x="5" y="1.5" width="3.5" height="13" fill="#eb7400" />
          <rect x="9.5" y="1.5" width="13" height="13" fill="#8d153a" />
        </svg>
      )
    case 'KZ':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#00afca" />
          <circle cx="12" cy="7.5" r="2.8" fill="#fec50c" />
        </svg>
      )
    case 'GE':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#fff" />
          <rect x="10.4" width="3.2" height="16" fill="#ff0000" />
          <rect y="6.4" width="24" height="3.2" fill="#ff0000" />
          <circle cx="5.2" cy="3.2" r="1" fill="#ff0000" />
          <circle cx="18.8" cy="3.2" r="1" fill="#ff0000" />
          <circle cx="5.2" cy="12.8" r="1" fill="#ff0000" />
          <circle cx="18.8" cy="12.8" r="1" fill="#ff0000" />
        </svg>
      )
    case 'BY':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="10.5" fill="#d22730" />
          <rect y="10.5" width="24" height="5.5" fill="#009739" />
          <rect width="3.5" height="16" fill="#fff" />
        </svg>
      )
    case 'CY':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="24" height="16" fill="#fff" />
          <ellipse cx="12" cy="7.5" rx="4.5" ry="2.6" fill="#d57800" />
          <path d="M8.5 11.5 Q12 13.5 15.5 11.5" fill="none" stroke="#4e5b31" strokeWidth="1.2" />
        </svg>
      )
    case 'MT':
      return (
        <svg viewBox="0 0 24 16" className={className} aria-hidden="true">
          <rect width="12" height="16" fill="#fff" />
          <rect x="12" width="12" height="16" fill="#cf142b" />
          <rect x="2.2" y="2.2" width="2.4" height="2.4" fill="#a1a1aa" />
        </svg>
      )
    default:
      return <Globe className={className || 'w-3.5 h-3.5 text-zinc-400 shrink-0'} />
  }
}

interface Props {
  code?: string
  showName?: boolean
}

export function RegionBadge({ code, showName = false }: Props) {
  const c = normalizeRegionCode(code)
  if (!c) return null
  const label = regionName(c)

  return (
    <span
      title={label}
      className="inline-flex items-center gap-1.5 text-[11px] px-2 py-0.5 rounded-full bg-[var(--ok-fill)] text-[var(--ok-text-2)] shrink-0"
    >
      <FlagSvg code={c} />
      <span>{showName && label !== c ? `${c} · ${label}` : c}</span>
    </span>
  )
}
