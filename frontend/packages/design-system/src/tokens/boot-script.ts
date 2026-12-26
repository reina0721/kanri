import {
  DARK_CANVAS_HEX,
  DEFAULT_PALETTE_ID,
  DEFAULT_SEED_HEX,
  LIGHT_CANVAS_HEX,
  PRESET_THEME_PALETTES,
  normalizeHexColor,
} from './palette.ts'

export const THEME_PREF_STORAGE_KEY = 'prefs:visual:v2'
export const THEME_PREF_WEB_STORAGE_FULL_KEY = 'dokidoki:web:prefs:visual:v2'

export type WallpaperPresetId = 'none' | 'sakura-breeze' | 'starlight-harbor' | 'atelier-sky' | 'custom'

export interface VisualPreferencesSnapshot {
  readonly themeType: 'system' | 'light' | 'dark'
  readonly paletteId: string
  readonly customSeedHex: string
  readonly acrylicEnabled: boolean
  readonly coloredDock: boolean
  readonly reducedMotion: boolean
  /**
   * Optional opt-in canvas wallpaper preset (`'none'` keeps 100% pure `#ffffff` / `#141416` default canvas).
   */
  readonly wallpaperId?: WallpaperPresetId
}

export const DEFAULT_VISUAL_PREFERENCES: VisualPreferencesSnapshot = {
  themeType: 'system',
  paletteId: DEFAULT_PALETTE_ID,
  customSeedHex: DEFAULT_SEED_HEX,
  acrylicEnabled: true,
  coloredDock: false,
  reducedMotion: false,
  wallpaperId: 'none',
}

export function resolveEffectiveSeedHex(prefs: Pick<VisualPreferencesSnapshot, 'paletteId' | 'customSeedHex'>): string {
  if (prefs.paletteId === 'custom') {
    return normalizeHexColor(prefs.customSeedHex, DEFAULT_SEED_HEX)
  }
  const found = PRESET_THEME_PALETTES.find(p => p.id === prefs.paletteId)
  return found ? found.hex : DEFAULT_SEED_HEX
}

/**
 * First-byte inline critical CSS injected at the very front of `<head>`:
 * - Synchronously locks pure light (`#ffffff`) and obsidian dark (`#141416`) canvas,
 *   text ink, and `color-scheme` (including OS dark fallback before JS runs).
 * - Suppresses unstyled blue link flashes and caps ONLY completely bare unmeasured,
 *   unclassed, unstyled `<svg>` icons via zero-specificity `:where(...)` so fluid
 *   vector illustrations (`CoverSceneArt`, `ThemeSchemeCard`) are never clamped by
 *   orthogonal `max-width` / `max-height` cascade rules.
 */
export function getCriticalBootCss(): string {
  return [
    `:root{color-scheme:light;background-color:${LIGHT_CANVAS_HEX};color:#1f2328}`,
    `:root[data-theme='dark']{color-scheme:dark;background-color:${DARK_CANVAS_HEX};color:#f4f5f7}`,
    `@media(prefers-color-scheme:dark){:root:not([data-theme='light']){color-scheme:dark;background-color:${DARK_CANVAS_HEX};color:#f4f5f7}}`,
    `body{margin:0;min-height:100dvh;background-color:inherit;color:inherit}`,
    `:where(a){color:inherit;text-decoration:none}`,
    `:where(svg:not([width]):not([height]):not([class]):not([style])){max-width:1.5em;max-height:1.5em}`,
  ].join('')
}

/**
 * Synchronous zero-FOUC inline `<head>` script locking theme attributes AND precompiling
 * the full light/dark OKLab derived palette `<style data-dkf-palette="true">` before first paint:
 * - Eliminates derived token jumps (`--dkf-accent-text`, `--dkf-on-accent`, `--dkf-accent-soft`,
 *   `--dkf-shadow-air`, `--dkf-glow-accent`, `--dkf-ripple-tinted`) between SSR first paint and
 *   client `AppShellProvider` hydration for both preset and arbitrary custom hex seeds.
 * - Keeps `document.documentElement.style.length === 0` from frame 0 (zero inline style residue).
 */
export function getThemeBootInlineScript(): string {
  const presetMap = Object.fromEntries(PRESET_THEME_PALETTES.map(p => [p.id, p.hex]))
  return `(function(){try{var d=document.documentElement;var m=${JSON.stringify(presetMap)};var raw=localStorage.getItem(${JSON.stringify(THEME_PREF_WEB_STORAGE_FULL_KEY)});var p=raw?JSON.parse(raw):null;var t=p&&p.themeType?p.themeType:'system';var dark=t==='dark'||(t==='system'&&window.matchMedia&&window.matchMedia('(prefers-color-scheme: dark)').matches);d.dataset.theme=dark?'dark':'light';var tc=dark?${JSON.stringify(DARK_CANVAS_HEX)}:${JSON.stringify(LIGHT_CANVAS_HEX)};var meta=document.querySelector('meta[name="theme-color"]');if(!meta&&document.head){meta=document.createElement('meta');meta.name='theme-color';document.head.appendChild(meta);}if(meta){meta.setAttribute('content',tc);}var pid=p&&p.paletteId?p.paletteId:${JSON.stringify(DEFAULT_PALETTE_ID)};var hex=pid==='custom'&&p&&typeof p.customSeedHex==='string'&&/^#[0-9a-f]{6}$/i.test(p.customSeedHex)?p.customSeedHex.toLowerCase():(m[pid]||${JSON.stringify(DEFAULT_SEED_HEX)});d.dataset.seed=hex;d.dataset.acrylic=(p&&p.acrylicEnabled===false)?'off':'on';d.dataset.coloredDock=(p&&p.coloredDock===true)?'true':'false';var wp=(p&&typeof p.wallpaperId==='string')?p.wallpaperId:'none';if(wp&&wp!=='none'){d.dataset.wallpaper=wp;}var rm=(p&&p.reducedMotion===true)||(window.matchMedia&&window.matchMedia('(prefers-reduced-motion: reduce)').matches);d.dataset.reducedMotion=rm?'true':'false';var cl=function(v,a,b){return Math.max(a,Math.min(b,v));};var toRgb=function(h){var s=h.slice(1);return[parseInt(s.slice(0,2),16)/255,parseInt(s.slice(2,4),16)/255,parseInt(s.slice(4,6),16)/255];};var toHex=function(u){var f=function(x){return Math.round(cl(x,0,1)*255).toString(16).padStart(2,'0');};return'#'+f(u[0])+f(u[1])+f(u[2]);};var s2l=function(c){return c<=0.04045?c/12.92:Math.pow((c+0.055)/1.055,2.4);};var l2s=function(c){var v=cl(c,0,1);return v<=0.0031308?12.92*v:1.055*Math.pow(v,1/2.4)-0.055;};var lum=function(h){var u=toRgb(h);return 0.2126*s2l(u[0])+0.7152*s2l(u[1])+0.0722*s2l(u[2]);};var toLab=function(h){var u=toRgb(h),lr=s2l(u[0]),lg=s2l(u[1]),lb=s2l(u[2]);var l=Math.cbrt(0.4122214708*lr+0.5363325363*lg+0.0514459929*lb);var m2=Math.cbrt(0.2119034982*lr+0.6806995451*lg+0.1073969566*lb);var s=Math.cbrt(0.0883024619*lr+0.2817188376*lg+0.6299787005*lb);return[0.2104542553*l+0.793617785*m2-0.0040720468*s,1.9779984951*l-2.428592205*m2+0.4505937099*s,0.0259040371*l+0.7827717662*m2-0.808675766*s];};var lab2h=function(lab){var L=lab[0],a=lab[1],b=lab[2];var l=Math.pow(L+0.3963377774*a+0.2158037573*b,3);var m2=Math.pow(L-0.1055613458*a-0.0638541728*b,3);var s=Math.pow(L-0.0894841775*a-1.291485548*b,3);return toHex([l2s(4.0767416621*l-3.3077115913*m2+0.2309699292*s),l2s(-1.2684380046*l+2.6097574011*m2-0.3413193965*s),l2s(-0.0041960863*l-0.7034186147*m2+1.707614701*s)]);};var mix=function(a,b,w){var c1=toLab(a),c2=toLab(b);return lab2h([c1[0]*(1-w)+c2[0]*w,c1[1]*(1-w)+c2[1]*w,c1[2]*(1-w)+c2[2]*w]);};var rgba=function(h,al){var u=toRgb(h);return'rgb('+Math.round(u[0]*255)+' '+Math.round(u[1]*255)+' '+Math.round(u[2]*255)+' / '+Number(cl(al,0,1).toFixed(3))+')';};var mk=function(isD){var sl=lum(hex);var ac=hex;if(isD&&sl<0.03){ac=mix(hex,'#ffffff',0.52);}else if(!isD&&sl>0.97){ac='#596069';}var al=lum(ac);var on=al>0.42?'#18181b':'#ffffff';var hv=mix(ac,'#ffffff',isD?0.14:0.18);var pr=mix(ac,'#000000',0.045);var ds=mix(ac,isD?'#1e1f23':'#ffffff',isD?0.56:0.6);var at=ac;if(!isD&&al>0.52){at=mix(ac,'#1f2328',0.36);}else if(isD&&al<0.12){at=mix(ac,'#ffffff',0.36);}var ic=mix(ac,isD?'#d8dce2':'#64686e',0.93);var sh=mix(ac,'#b3b3b3',0.8);var base=isD?'color-scheme:dark;--dkf-bg:#141416;--dkf-surface-elevated:#1e1f23;--dkf-surface-subtle:#191a1e;':'color-scheme:light;--dkf-bg:#ffffff;--dkf-surface-elevated:#ffffff;--dkf-surface-subtle:#f8f9fa;';var vars=base+'--dkf-icon-color:'+ic+';--dkf-accent:'+ac+';--dkf-on-accent:'+on+';--dkf-accent-hover:'+hv+';--dkf-accent-pressed:'+pr+';--dkf-accent-disabled:'+ds+';--dkf-accent-text:'+at+';--dkf-accent-soft:'+rgba(ac,isD?0.16:0.1)+';--dkf-accent-soft-hover:'+rgba(ac,isD?0.24:0.16)+';--dkf-accent-ring:'+rgba(ac,isD?0.38:0.32)+';--dkf-ripple-tinted:'+rgba(isD?ac:pr,isD?0.26:0.22)+';--dkf-ripple-on-accent:'+(al>0.42?(isD?'rgb(0 0 0 / 0.2)':'rgb(0 0 0 / 0.18)'):(isD?'rgb(255 255 255 / 0.28)':'rgb(255 255 255 / 0.3)'))+';--dkf-glow-accent:'+(isD?'0 8px 24px -4px '+rgba(ac,0.44)+', 0 2px 8px '+rgba(ac,0.18):'0 6px 22px -4px '+rgba(ac,0.36)+', 0 2px 8px '+rgba(ac,0.14))+';--dkf-shadow-accent:'+(isD?'0 4px 14px -2px '+rgba(ac,0.36):'0 4px 12px -2px '+rgba(ac,0.34))+';--dkf-shadow-accent-hover:'+(isD?'0 8px 22px -3px '+rgba(ac,0.46):'0 8px 20px -3px '+rgba(ac,0.42))+';--dkf-shadow-colored-dock:'+(isD?'0 10px 28px -4px '+rgba(ac,0.42):'0 8px 24px -4px '+rgba(ac,0.45))+';--dkf-shadow-ball-on:'+(isD?'0 2px 8px '+rgba(ac,0.52):'0 2px 7px '+rgba(ac,0.48)+', 0 0 2px '+rgba(ac,0.32))+';';if(!isD){vars+='--dkf-tray-sheet-shadow:0 8px 20px -10px '+rgba(sh,0.34)+', 0 1px 3px rgb(15 23 42 / 0.045);--dkf-shadow-air:0 6px 20px -4px '+rgba(sh,0.26)+', 0 2px 6px rgb(0 0 0 / 0.03);--dkf-shadow-card-hover:0 12px 28px -6px '+rgba(sh,0.34)+', 0 3px 10px -2px '+rgba(sh,0.14)+';--dkf-shadow-float:0 10px 30px -6px '+rgba(sh,0.3)+', 0 2px 8px rgb(0 0 0 / 0.04);--dkf-shadow-modal:0 24px 56px -12px '+rgba(sh,0.4)+', 0 6px 18px -4px rgb(0 0 0 / 0.05);--dkf-shadow-ball-off:0 2px 5px '+rgba(sh,0.42)+', 0 0 2px rgb(0 0 0 / 0.08);';}else{vars+='--dkf-shadow-card-hover:0 14px 32px -6px rgb(0 0 0 / 0.58), 0 0 20px -6px '+rgba(ac,0.18)+';';}return':root[data-seed][data-theme="'+(isD?'dark':'light')+'"]{'+vars+'}';};if(document.head){var st=document.head.querySelector('style[data-dkf-palette="true"]');if(!st){st=document.createElement('style');st.setAttribute('data-dkf-palette','true');document.head.appendChild(st);}st.setAttribute('data-dkf-palette-seed',hex);st.textContent=mk(false)+'\\n'+mk(true);}d.dataset.booting='true';requestAnimationFrame(function(){d.removeAttribute('data-booting');});}catch(e){}})();`
}
