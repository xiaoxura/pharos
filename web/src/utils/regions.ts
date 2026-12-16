export interface RegionOption {
  code: string
  name: string
  area: string
}

export const REGION_OPTIONS: RegionOption[] = [
  // 东亚与港澳台
  { code: 'HK', name: '中国香港', area: '亚太' },
  { code: 'TW', name: '中国台湾', area: '亚太' },
  { code: 'MO', name: '中国澳门', area: '亚太' },
  { code: 'CN', name: '中国大陆', area: '亚太' },
  { code: 'JP', name: '日本', area: '亚太' },
  { code: 'SG', name: '新加坡', area: '亚太' },
  { code: 'KR', name: '韩国', area: '亚太' },
  { code: 'MY', name: '马来西亚', area: '亚太' },
  { code: 'TH', name: '泰国', area: '亚太' },
  { code: 'VN', name: '越南', area: '亚太' },
  { code: 'PH', name: '菲律宾', area: '亚太' },
  { code: 'ID', name: '印度尼西亚', area: '亚太' },
  { code: 'KH', name: '柬埔寨', area: '亚太' },
  { code: 'IN', name: '印度', area: '亚太' },
  { code: 'PK', name: '巴基斯坦', area: '亚太' },
  { code: 'BD', name: '孟加拉国', area: '亚太' },
  { code: 'LK', name: '斯里兰卡', area: '亚太' },
  { code: 'MN', name: '蒙古', area: '亚太' },
  { code: 'AU', name: '澳大利亚', area: '大洋洲' },
  { code: 'NZ', name: '新西兰', area: '大洋洲' },

  // 北美与拉美
  { code: 'US', name: '美国', area: '美洲' },
  { code: 'CA', name: '加拿大', area: '美洲' },
  { code: 'MX', name: '墨西哥', area: '美洲' },
  { code: 'BR', name: '巴西', area: '美洲' },
  { code: 'AR', name: '阿根廷', area: '美洲' },
  { code: 'CL', name: '智利', area: '美洲' },
  { code: 'CO', name: '哥伦比亚', area: '美洲' },
  { code: 'PE', name: '秘鲁', area: '美洲' },
  { code: 'PA', name: '巴拿马', area: '美洲' },

  // 欧洲
  { code: 'GB', name: '英国', area: '欧洲' },
  { code: 'DE', name: '德国', area: '欧洲' },
  { code: 'NL', name: '荷兰', area: '欧洲' },
  { code: 'FR', name: '法国', area: '欧洲' },
  { code: 'CH', name: '瑞士', area: '欧洲' },
  { code: 'LU', name: '卢森堡', area: '欧洲' },
  { code: 'AT', name: '奥地利', area: '欧洲' },
  { code: 'BE', name: '比利时', area: '欧洲' },
  { code: 'IE', name: '爱尔兰', area: '欧洲' },
  { code: 'IT', name: '意大利', area: '欧洲' },
  { code: 'ES', name: '西班牙', area: '欧洲' },
  { code: 'PT', name: '葡萄牙', area: '欧洲' },
  { code: 'SE', name: '瑞典', area: '欧洲' },
  { code: 'FI', name: '芬兰', area: '欧洲' },
  { code: 'NO', name: '挪威', area: '欧洲' },
  { code: 'DK', name: '丹麦', area: '欧洲' },
  { code: 'IS', name: '冰岛', area: '欧洲' },
  { code: 'PL', name: '波兰', area: '欧洲' },
  { code: 'CZ', name: '捷克', area: '欧洲' },
  { code: 'HU', name: '匈牙利', area: '欧洲' },
  { code: 'RO', name: '罗马尼亚', area: '欧洲' },
  { code: 'BG', name: '保加利亚', area: '欧洲' },
  { code: 'GR', name: '希腊', area: '欧洲' },
  { code: 'UA', name: '乌克兰', area: '欧洲' },
  { code: 'MD', name: '摩尔多瓦', area: '欧洲' },
  { code: 'EE', name: '爱沙尼亚', area: '欧洲' },
  { code: 'LV', name: '拉脱维亚', area: '欧洲' },
  { code: 'LT', name: '立陶宛', area: '欧洲' },
  { code: 'SK', name: '斯洛伐克', area: '欧洲' },
  { code: 'SI', name: '斯洛文尼亚', area: '欧洲' },
  { code: 'HR', name: '克罗地亚', area: '欧洲' },
  { code: 'RS', name: '塞尔维亚', area: '欧洲' },
  { code: 'RU', name: '俄罗斯', area: '欧洲' },
  { code: 'BY', name: '白俄罗斯', area: '欧洲' },
  { code: 'CY', name: '塞浦路斯', area: '欧洲' },
  { code: 'MT', name: '马耳他', area: '欧洲' },

  // 中东、中亚与高加索
  { code: 'TR', name: '土耳其', area: '中东/中亚' },
  { code: 'AE', name: '阿联酋', area: '中东/中亚' },
  { code: 'IL', name: '以色列', area: '中东/中亚' },
  { code: 'SA', name: '沙特阿拉伯', area: '中东/中亚' },
  { code: 'QA', name: '卡塔尔', area: '中东/中亚' },
  { code: 'BH', name: '巴林', area: '中东/中亚' },
  { code: 'KW', name: '科威特', area: '中东/中亚' },
  { code: 'OM', name: '阿曼', area: '中东/中亚' },
  { code: 'KZ', name: '哈萨克斯坦', area: '中东/中亚' },
  { code: 'UZ', name: '乌兹别克斯坦', area: '中东/中亚' },
  { code: 'GE', name: '格鲁吉亚', area: '中东/中亚' },
  { code: 'AM', name: '亚美尼亚', area: '中东/中亚' },
  { code: 'AZ', name: '阿塞拜疆', area: '中东/中亚' },

  // 非洲
  { code: 'ZA', name: '南非', area: '非洲' },
  { code: 'EG', name: '埃及', area: '非洲' },
  { code: 'NG', name: '尼日利亚', area: '非洲' },
  { code: 'KE', name: '肯尼亚', area: '非洲' },
  { code: 'MA', name: '摩洛哥', area: '非洲' },
]

const REGION_MAP = new Map(REGION_OPTIONS.map((r) => [r.code, r.name]))

let displayNames: Intl.DisplayNames | null = null
try {
  if (typeof Intl !== 'undefined' && typeof Intl.DisplayNames === 'function') {
    displayNames = new Intl.DisplayNames(['zh-CN'], { type: 'region' })
  }
} catch {
  displayNames = null
}

export function normalizeRegionCode(code?: string): string {
  const c = (code ?? '').trim().toUpperCase()
  return c === 'UK' ? 'GB' : c
}

/**
 * Resolves any ISO 3166-1 alpha-2 country/region code to a Chinese display name.
 * Uses our curated table first, then falls back to native Intl.DisplayNames covering all 249 ISO regions.
 */
export function regionName(code?: string): string {
  const c = normalizeRegionCode(code)
  if (!c) return ''
  const curated = REGION_MAP.get(c)
  if (curated) return curated
  if (/^[A-Z]{2}$/.test(c) && displayNames) {
    try {
      const resolved = displayNames.of(c)
      if (resolved && resolved !== c) return resolved
    } catch {
      // ignore invalid ISO codes
    }
  }
  return c
}
