import type { ComputedMotion, SimulationConfig } from '../types';
import { bearingAtRatio, pathTotalLength, pointAtRatio, type LngLat } from './track';

/**
 * 生成可直接粘贴到浏览器 F12 Console 运行的 IIFE 脚本。
 * 内嵌当前区间的实轨道折线，按设定时速沿真实轨迹推进并实时更新航向角，
 * 同时暴露 openShinkansenMap() 跳转到谷歌地图。
 */
export function buildScript(
  m: ComputedMotion,
  config: SimulationConfig,
  path: LngLat[],
  startRatio: number = config.startRatio,
): string {
  const selector = config.autoClickSelector.trim();
  const autoClickBlock = selector
    ? `\n  const btn = document.querySelector(${JSON.stringify(selector)});\n  if (btn && getComputedStyle(btn).display !== 'none') btn.click();`
    : '';
  const logEveryN = Math.max(1, Math.floor(config.logEveryN) || 10);
  const ratio = Math.min(1, Math.max(0, startRatio));

  const fallbackPath: LngLat[] = [
    [m.from.lng, m.from.lat],
    [m.to.lng, m.to.lat],
  ];
  const rawPath = path.length >= 2 ? path : fallbackPath;
  const effectivePath: LngLat[] = rawPath.filter(
    (pt, idx) => idx === 0 || pt[0] !== rawPath[idx - 1][0] || pt[1] !== rawPath[idx - 1][1],
  );
  if (effectivePath.length < 2) effectivePath.push(fallbackPath[1]);

  const [initLng, initLat] = pointAtRatio(effectivePath, ratio);
  const initHeading = Math.round((bearingAtRatio(effectivePath, ratio) + 360) % 360);
  const totalMeters = pathTotalLength(effectivePath);
  const startDist = totalMeters * ratio;
  const stepMeters = m.speedMs * (config.intervalMs / 1000);
  const trackLiteral = effectivePath
    .map(([lng, lat]) => `[${Number(lat.toFixed(5))},${Number(lng.toFixed(5))}]`)
    .join(',');

  return `(() => {
  const track = [${trackLiteral}]; // ${m.line.name}：${m.from.name} → ${m.to.name} 实轨道折线 [lat, lng]
  const cum = [0];
  for (let i = 1; i < track.length; i++) {
    const [lat1, lng1] = track[i - 1], [lat2, lng2] = track[i];
    const dx = (lng2 - lng1) * 111320 * Math.cos(((lat1 + lat2) / 2) * Math.PI / 180);
    const dy = (lat2 - lat1) * 110540;
    cum.push(cum[i - 1] + Math.hypot(dx, dy));
  }
  const posAt = (d) => {
    let i = 1;
    while (i < cum.length - 1 && cum[i] < d) i++;
    const segLen = cum[i] - cum[i - 1] || 1;
    const t = (d - cum[i - 1]) / segLen;
    const [lat1, lng1] = track[i - 1], [lat2, lng2] = track[i];
    const lat = lat1 + (lat2 - lat1) * t;
    const lng = lng1 + (lng2 - lng1) * t;
    const dx = (lng2 - lng1) * Math.cos(((lat1 + lat2) / 2) * Math.PI / 180);
    const heading = (Math.atan2(dx, lat2 - lat1) * 180 / Math.PI + 360) % 360;
    return { lat, lng, heading };
  };

  const stepMeters = ${stepMeters.toFixed(2)}; // ≈${config.speedKmh} km/h，每 ${config.intervalMs} ms 沿轨道前进
  let dist = ${startDist.toFixed(2)};
  let cur = { lat: ${initLat.toFixed(6)}, lng: ${initLng.toFixed(6)} };
  let heading = ${initHeading};
  const watchers = new Map();
  let timer = null, n = 0;

  const makePos = () => ({
    coords: {
      latitude: cur.lat, longitude: cur.lng,
      accuracy: ${config.accuracy}, altitude: null, altitudeAccuracy: null,
      heading: Math.round(heading), speed: ${Number(m.speedMs.toFixed(1))}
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
        dist += stepMeters; n++;
        const pt = posAt(dist);
        cur.lat = pt.lat; cur.lng = pt.lng; heading = pt.heading;
        const p = makePos();
        watchers.forEach(fn => fn(p));
        if (n % ${logEveryN} === 0) console.log('已模拟移动', n, '次', cur.lat.toFixed(5), cur.lng.toFixed(5), Math.round(heading) + '°');
      }, ${config.intervalMs});
    }
    ok(makePos());
    return id;
  };
  geo.clearWatch = (id) => watchers.delete(id);${autoClickBlock}
  console.log('定位已接管：${m.line.name} ${m.from.name} → ${m.to.name} (${config.speedKmh} km/h，沿实轨道行驶)，调用 openShinkansenMap() 可在谷歌地图查看当前位置');
})();`;
}

export function scriptFileName(m: ComputedMotion): string {
  return `shinkansen-${m.line.id}-${m.from.name}-${m.to.name}.js`;
}
