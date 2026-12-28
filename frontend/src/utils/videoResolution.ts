const VIDEO_RESOLUTION_ALIASES: Readonly<Record<string, string>> = {
  sd: '480p', hd: '720p', full_hd: '1080p', 'full-hd': '1080p', fhd: '1080p',
  qhd: '1440p', '2k': '2k', '4k': '2160p', uhd: '2160p',
}

export function normalizeVideoResolution(raw: string): string | null {
  const value = raw.trim().toLowerCase()
  if (value === '') return ''
  if (Object.prototype.hasOwnProperty.call(VIDEO_RESOLUTION_ALIASES, value)) return VIDEO_RESOLUTION_ALIASES[value]
  const pixels = /^([1-9][0-9]{0,8})p?$/.exec(value)
  if (pixels) return pixels[1] + 'p'
  const dimensions = /^([1-9][0-9]{0,8})\s*[x×]\s*([1-9][0-9]{0,8})$/.exec(value)
  return dimensions ? Math.min(Number(dimensions[1]), Number(dimensions[2])) + 'p' : null
}

export const VIDEO_RESOLUTIONS = ['360p', '480p', '608p', '720p', '768p', '896p', '960p', '1080p', '1088p', '1280p', '1440p', '2k', '2160p'] as const
