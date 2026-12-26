import { useId, type CSSProperties } from 'react'

export type CoverSceneId =
  | 'sakura-train'
  | 'starlight-live'
  | 'atelier-clouds'
  | 'cyber-rain'
  | 'summer-sea'
  | 'cafe-sketch'
  | 'chiptune-night'
  | 'kinetic-poster'

/**
 * Dominant artwork accent hex per built-in cover scene (encapsulated in `@kanri/design-system`
 * so consumer routes drive `<CoverAtmosphereScope>` with zero raw hex literals).
 */
export const COVER_SCENE_ACCENT_HEX: Readonly<Record<CoverSceneId, string>> = {
  'sakura-train': '#e47ea8',
  'starlight-live': '#7c5ce0',
  'atelier-clouds': '#4fa8e8',
  'cyber-rain': '#2ac4ba',
  'summer-sea': '#3aa0df',
  'cafe-sketch': '#7ac282',
  'chiptune-night': '#8d65e6',
  'kinetic-poster': '#f07898',
}

export const COVER_ATMOSPHERE_DIAGNOSTIC_SAMPLES = [
  { id: 'sakura', label: '樱花霓虹', hex: '#ff3b8d', desc: '高饱和霓虹输入自动钳制色度，不刺眼不脏底' },
  { id: 'emerald', label: '晴空翠绿', hex: '#14b886', desc: '明度钳制确保标题与标签清晰可读' },
  { id: 'solar', label: '亮黄荧光', hex: '#fff200', desc: '过亮荧光黄安全压入舒适区间' },
  { id: 'mono', label: '纯灰无彩色', hex: '#888888', desc: '低色度黑白灰封面自动回退至当前主题个性色' },
] as const

export interface CoverSceneArtProps {
  readonly scene: CoverSceneId
  readonly className?: string
  readonly style?: CSSProperties
}

/**
 * Crisp illustrated 16:9 vector cover scenes for community anime, music, illustration,
 * otomad, tech, and design works. Encapsulated inside `@kanri/design-system` so
 * consumer routes remain 100% free of raw color literals while presenting rich artwork.
 */
export function CoverSceneArt({ scene, className, style }: CoverSceneArtProps) {
  const uid = useId()
  const svgClassName = ['dkf-cover-scene-art', className].filter(Boolean).join(' ')
  switch (scene) {
    case 'sakura-train': {
      const skyId = `${uid}-sakura-sky`
      const seaId = `${uid}-sakura-sea`
      return (
        <svg
          viewBox="0 0 320 180"
          className={svgClassName}
          style={style}
          aria-hidden="true"
        >
          <defs>
            <linearGradient id={skyId} x1="0" y1="0" x2="0.2" y2="1">
              <stop offset="0%" stopColor="#6989d8" />
              <stop offset="52%" stopColor="#d98fb8" />
              <stop offset="100%" stopColor="#ffd1c9" />
            </linearGradient>
            <linearGradient id={seaId} x1="0" y1="0" x2="1" y2="0">
              <stop offset="0%" stopColor="#5278b8" />
              <stop offset="100%" stopColor="#8ca6d9" />
            </linearGradient>
          </defs>
          <rect width="320" height="180" fill={`url(#${skyId})`} />
          <circle cx="242" cy="64" r="24" fill="#fff6ea" opacity="0.92" />
          <circle cx="242" cy="64" r="36" fill="#fff6ea" opacity="0.2" />
          <path
            d="M0 108 Q42 92 84 104 T172 100 T260 105 T320 98 L320 132 L0 132 Z"
            fill="#fff3f2"
            opacity="0.76"
          />
          <rect y="122" width="320" height="58" fill={`url(#${seaId})`} />
          <rect x="208" y="130" width="66" height="2.5" rx="1.2" fill="#ffe9dc" opacity="0.72" />
          <rect x="218" y="138" width="46" height="2" rx="1" fill="#ffe9dc" opacity="0.54" />
          <rect y="138" width="320" height="10" fill="#3a3d56" />
          <rect x="26" y="114" width="214" height="24" rx="5" fill="#fff9fb" />
          <rect x="26" y="129" width="214" height="5" fill="#f06e8e" />
          {[40, 74, 108, 142, 176, 206].map(x => (
            <rect key={x} x={x} y="119" width="22" height="8" rx="2" fill="#ffe3b8" />
          ))}
          <rect x="58" y="68" width="3" height="70" fill="#353852" opacity="0.72" />
          <rect x="268" y="62" width="3" height="76" fill="#353852" opacity="0.72" />
          <path d="M0 74 Q130 88 320 68" stroke="#353852" strokeWidth="1.2" fill="none" opacity="0.45" />
          {[
            [36, 36, 6],
            [92, 52, 4.5],
            [144, 30, 5.5],
            [188, 66, 4],
            [284, 42, 6],
            [262, 92, 4.5],
            [74, 86, 5],
          ].map(([cx, cy, r], idx) => (
            <ellipse
              key={idx}
              cx={cx}
              cy={cy}
              rx={r}
              ry={(r ?? 4) * 0.62}
              transform={`rotate(${idx * 28} ${cx} ${cy})`}
              fill="#ffdbe6"
              opacity="0.92"
            />
          ))}
        </svg>
      )
    }

    case 'starlight-live': {
      const bgId = `${uid}-live-bg`
      const glowId = `${uid}-live-glow`
      return (
        <svg
          viewBox="0 0 320 180"
          className={svgClassName}
          style={style}
          aria-hidden="true"
        >
          <defs>
            <linearGradient id={bgId} x1="0" y1="0" x2="1" y2="1">
              <stop offset="0%" stopColor="#1b1c3a" />
              <stop offset="55%" stopColor="#3b2c6e" />
              <stop offset="100%" stopColor="#8a3f7d" />
            </linearGradient>
            <radialGradient id={glowId} cx="50%" cy="42%" r="48%">
              <stop offset="0%" stopColor="#ff88b7" stopOpacity="0.68" />
              <stop offset="100%" stopColor="#ff88b7" stopOpacity="0" />
            </radialGradient>
          </defs>
          <rect width="320" height="180" fill={`url(#${bgId})`} />
          <rect width="320" height="180" fill={`url(#${glowId})`} />
          <polygon points="62,0 116,180 156,180 86,0" fill="#7ec8ff" opacity="0.16" />
          <polygon points="258,0 164,180 204,180 234,0" fill="#ff94c2" opacity="0.18" />
          {[32, 48, 64, 80, 96, 112, 128, 144, 160, 176, 192, 208, 224, 240, 256, 272].map((x, idx) => {
            const h = 18 + ((idx * 19 + 11) % 52)
            return (
              <rect
                key={x}
                x={x}
                y={136 - h}
                width="9"
                height={h}
                rx="4.5"
                fill={idx % 2 === 0 ? '#ff8fb8' : '#7fd6ff'}
                opacity="0.86"
              />
            )
          })}
          {[
            [44, 34],
            [118, 24],
            [196, 30],
            [276, 44],
            [154, 48],
          ].map(([cx, cy], idx) => (
            <circle key={idx} cx={cx} cy={cy} r="2.4" fill="#ffffff" opacity="0.9" />
          ))}
          <ellipse cx="160" cy="158" rx="136" ry="18" fill="#121228" opacity="0.72" />
        </svg>
      )
    }

    case 'atelier-clouds': {
      const skyId = `${uid}-sky-clear`
      return (
        <svg
          viewBox="0 0 320 180"
          className={svgClassName}
          style={style}
          aria-hidden="true"
        >
          <defs>
            <linearGradient id={skyId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#48a5f5" />
              <stop offset="62%" stopColor="#8ed0ff" />
              <stop offset="100%" stopColor="#dff5ff" />
            </linearGradient>
          </defs>
          <rect width="320" height="180" fill={`url(#${skyId})`} />
          <g fill="#ffffff" opacity="0.95">
            <circle cx="88" cy="108" r="28" />
            <circle cx="122" cy="96" r="36" />
            <circle cx="162" cy="104" r="30" />
            <circle cx="218" cy="94" r="34" />
            <circle cx="254" cy="110" r="26" />
            <rect x="64" y="106" width="210" height="36" rx="16" />
          </g>
          <path d="M0 144 Q100 122 214 140 T320 134 L320 180 L0 180 Z" fill="#67c587" />
          <path d="M0 156 Q142 138 320 152 L320 180 L0 180 Z" fill="#49a86d" />
          <rect x="132" y="72" width="58" height="44" rx="5" fill="#fffaf3" />
          <rect x="137" y="77" width="48" height="34" rx="3" fill="#ffd2df" />
          <circle cx="152" cy="90" r="7" fill="#f06e8e" />
          <path d="M137 106 L154 94 L168 103 L177 96 L185 106 L185 111 L137 111 Z" fill="#6b93d6" />
        </svg>
      )
    }

    case 'cyber-rain': {
      const cyberId = `${uid}-cyber`
      return (
        <svg
          viewBox="0 0 320 180"
          className={svgClassName}
          style={style}
          aria-hidden="true"
        >
          <defs>
            <linearGradient id={cyberId} x1="0" y1="0" x2="1" y2="1">
              <stop offset="0%" stopColor="#122138" />
              <stop offset="58%" stopColor="#1e3658" />
              <stop offset="100%" stopColor="#26546e" />
            </linearGradient>
          </defs>
          <rect width="320" height="180" fill={`url(#${cyberId})`} />
          <rect x="22" y="42" width="52" height="104" rx="3" fill="#182a45" />
          <rect x="84" y="26" width="64" height="120" rx="3" fill="#15253d" />
          <rect x="164" y="48" width="58" height="98" rx="3" fill="#192d4a" />
          <rect x="232" y="32" width="66" height="114" rx="3" fill="#14233b" />
          <rect x="96" y="46" width="14" height="42" rx="4" fill="#32d5c8" opacity="0.9" />
          <rect x="178" y="64" width="30" height="12" rx="4" fill="#ff73a1" opacity="0.92" />
          <rect x="246" y="54" width="12" height="36" rx="4" fill="#ffd06b" opacity="0.88" />
          <rect y="144" width="320" height="36" fill="#0f1b2e" />
          <rect x="90" y="152" width="28" height="4" rx="2" fill="#32d5c8" opacity="0.48" />
          <rect x="174" y="158" width="38" height="4" rx="2" fill="#ff73a1" opacity="0.52" />
          <rect x="242" y="153" width="22" height="4" rx="2" fill="#ffd06b" opacity="0.46" />
          {[36, 78, 124, 168, 212, 258, 294].map(x => (
            <line
              key={x}
              x1={x}
              y1="14"
              x2={x - 16}
              y2="136"
              stroke="#b7e8ff"
              strokeWidth="1"
              opacity="0.24"
            />
          ))}
        </svg>
      )
    }

    case 'summer-sea': {
      const summerId = `${uid}-summer`
      return (
        <svg
          viewBox="0 0 320 180"
          className={svgClassName}
          style={style}
          aria-hidden="true"
        >
          <defs>
            <linearGradient id={summerId} x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#2c92e6" />
              <stop offset="68%" stopColor="#82d4fa" />
              <stop offset="100%" stopColor="#d9f6ff" />
            </linearGradient>
          </defs>
          <rect width="320" height="180" fill={`url(#${summerId})`} />
          <circle cx="72" cy="48" r="18" fill="#fff9db" opacity="0.92" />
          <rect y="118" width="320" height="62" fill="#1f7bc9" />
          <path d="M0 124 Q80 118 160 124 T320 122 L320 132 L0 132 Z" fill="#52b4f2" opacity="0.7" />
          <path d="M182 142 Q236 116 320 128 L320 180 L166 180 Z" fill="#58b87e" />
          <rect x="234" y="68" width="16" height="56" rx="3" fill="#ffffff" />
          <rect x="234" y="84" width="16" height="8" fill="#f06e8e" />
          <rect x="231" y="62" width="22" height="7" rx="2" fill="#324866" />
          <polygon points="104,114 116,90 122,114" fill="#ffffff" />
          <rect x="100" y="115" width="26" height="4" rx="2" fill="#ffe29a" />
        </svg>
      )
    }

    case 'cafe-sketch': {
      const cafeId = `${uid}-cafe`
      return (
        <svg
          viewBox="0 0 320 180"
          className={svgClassName}
          style={style}
          aria-hidden="true"
        >
          <defs>
            <linearGradient id={cafeId} x1="0" y1="0" x2="1" y2="1">
              <stop offset="0%" stopColor="#fde9d9" />
              <stop offset="100%" stopColor="#f6cdd4" />
            </linearGradient>
          </defs>
          <rect width="320" height="180" fill={`url(#${cafeId})`} />
          <polygon points="0,0 176,0 248,180 0,180" fill="#fffaf4" opacity="0.45" />
          <g transform="rotate(-5 148 96)">
            <rect x="64" y="42" width="164" height="106" rx="8" fill="#d69c72" />
            <rect x="70" y="47" width="74" height="96" rx="4" fill="#fffdf9" />
            <rect x="148" y="47" width="74" height="96" rx="4" fill="#fffdf9" />
            <circle cx="184" cy="82" r="18" fill="#ffd6e2" />
            <rect x="84" y="64" width="46" height="6" rx="3" fill="#f06e8e" opacity="0.72" />
            <rect x="84" y="78" width="36" height="5" rx="2.5" fill="#9aa3b2" opacity="0.55" />
            <rect x="84" y="90" width="42" height="5" rx="2.5" fill="#9aa3b2" opacity="0.4" />
          </g>
          <circle cx="264" cy="72" r="24" fill="#ffffff" />
          <circle cx="264" cy="72" r="17" fill="#82c985" />
          <path d="M257 72 Q264 64 271 72" stroke="#ffffff" strokeWidth="2.2" fill="none" strokeLinecap="round" />
        </svg>
      )
    }

    case 'chiptune-night': {
      const chipId = `${uid}-chip`
      return (
        <svg
          viewBox="0 0 320 180"
          className={svgClassName}
          style={style}
          aria-hidden="true"
        >
          <defs>
            <linearGradient id={chipId} x1="0" y1="0" x2="1" y2="1">
              <stop offset="0%" stopColor="#261c4a" />
              <stop offset="100%" stopColor="#4c2c7a" />
            </linearGradient>
          </defs>
          <rect width="320" height="180" fill={`url(#${chipId})`} />
          <path
            d="M0 132 L320 132 M0 148 L320 148 M0 166 L320 166 M60 132 L20 180 M124 132 L106 180 M196 132 L214 180 M260 132 L300 180"
            stroke="#c58aff"
            strokeWidth="1.2"
            opacity="0.42"
          />
          <rect x="142" y="42" width="36" height="36" rx="8" fill="#ffd966" />
          <rect x="154" y="42" width="24" height="24" rx="5" fill="#35235f" />
          {[
            [62, 68, '#66e3d4'],
            [92, 86, '#ff85b3'],
            [218, 76, '#ff85b3'],
            [248, 58, '#66e3d4'],
          ].map(([x, y, fill], idx) => (
            <rect key={idx} x={Number(x)} y={Number(y)} width="14" height="14" rx="3" fill={String(fill)} />
          ))}
        </svg>
      )
    }

    case 'kinetic-poster': {
      const posterId = `${uid}-poster`
      return (
        <svg
          viewBox="0 0 320 180"
          className={svgClassName}
          style={style}
          aria-hidden="true"
        >
          <defs>
            <linearGradient id={posterId} x1="0" y1="0" x2="1" y2="1">
              <stop offset="0%" stopColor="#eef4ff" />
              <stop offset="100%" stopColor="#fdebf2" />
            </linearGradient>
          </defs>
          <rect width="320" height="180" fill={`url(#${posterId})`} />
          <circle cx="94" cy="92" r="52" fill="#f06e8e" opacity="0.86" />
          <circle cx="152" cy="92" r="52" fill="#4f9cf0" opacity="0.72" />
          <rect x="196" y="44" width="76" height="94" rx="18" fill="#ffb84d" opacity="0.84" />
          <rect x="44" y="132" width="232" height="10" rx="5" fill="#ffffff" opacity="0.82" />
        </svg>
      )
    }
  }
}
