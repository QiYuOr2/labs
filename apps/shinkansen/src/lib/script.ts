import type { ComputedMotion, SimulationConfig } from '../types';
import type { LatLng } from './track';

/**
 * 生成可直接粘贴到浏览器 F12 Console 运行的 IIFE 脚本。
 * cur 初始坐标跟随当前位置（试跑时实时更新），并暴露 openShinkansenMap() 跳转到谷歌地图。
 */
export function buildScript(
  m: ComputedMotion,
  config: SimulationConfig,
  pos: LatLng = { lat: m.startLat, lng: m.startLng },
): string {
  const selector = config.autoClickSelector.trim();
  const autoClickBlock = selector
    ? `\n  const btn = document.querySelector(${JSON.stringify(selector)});\n  if (btn && getComputedStyle(btn).display !== 'none') btn.click();`
    : '';
  const logEveryN = Math.max(1, Math.floor(config.logEveryN) || 10);

  return `(() => {
  const dLat = ${m.dLatPerStep.toFixed(6)}, dLng = ${m.dLngPerStep.toFixed(6)}; // ≈${config.speedKmh} km/h，${m.directionLabel}
  let cur = { lat: ${pos.lat.toFixed(6)}, lng: ${pos.lng.toFixed(6)} }; // ${m.line.name}：${m.from.name} → ${m.to.name}
  const watchers = new Map();
  let timer = null, n = 0;

  const makePos = () => ({
    coords: {
      latitude: cur.lat, longitude: cur.lng,
      accuracy: ${config.accuracy}, altitude: null, altitudeAccuracy: null,
      heading: ${Math.round(m.headingDeg)}, speed: ${Number(m.speedMs.toFixed(1))}
    },
    timestamp: Date.now()
  });

  const openGoogleMaps = () => {
    const url = \`https://www.google.com/maps/search/?api=1&query=\${cur.lat.toFixed(6)},\${cur.lng.toFixed(6)}\`;
    window.open(url, '_blank', 'noopener,noreferrer');
    return url;
  };
  window.openShinkansenMap = openGoogleMaps;

  const geo = navigator.geolocation;
  geo.getCurrentPosition = (ok) => setTimeout(() => ok(makePos()), 0);
  geo.watchPosition = (ok) => {
    const id = Math.floor(Math.random() * 1e9);
    watchers.set(id, ok);
    if (!timer) {
      timer = setInterval(() => {
        cur.lat += dLat; cur.lng += dLng; n++;
        const p = makePos();
        watchers.forEach(fn => fn(p));
        if (n % ${logEveryN} === 0) console.log('已模拟移动', n, '次', cur.lat.toFixed(5), cur.lng.toFixed(5));
      }, ${config.intervalMs});
    }
    ok(makePos());
    return id;
  };
  geo.clearWatch = (id) => watchers.delete(id);${autoClickBlock}
  console.log('定位已接管：${m.line.name} ${m.from.name} → ${m.to.name} (${config.speedKmh} km/h)，调用 openShinkansenMap() 可在谷歌地图查看当前位置');
})();`;
}

export function scriptFileName(m: ComputedMotion): string {
  return `shinkansen-${m.line.id}-${m.from.name}-${m.to.name}.js`;
}
