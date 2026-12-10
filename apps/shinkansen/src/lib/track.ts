import { SHINKANSEN_LINES } from '../data/lines';
import tracksData from '../data/tracks.json';

export type LngLat = [number, number];
export interface LatLng {
  lat: number;
  lng: number;
}

const TRACKS = tracksData as unknown as Record<string, LngLat[][]>;

/** 取某区间的实轨道折线（已按行驶方向定向）；缺失时退回站间直线 */
export function segmentPath(lineId: string, segmentIndex: number, reversed: boolean): LngLat[] {
  const line = SHINKANSEN_LINES.find((l) => l.id === lineId);
  const seg = TRACKS[lineId]?.[segmentIndex];
  if (!line || !seg) {
    const a = line?.stations[segmentIndex];
    const b = line?.stations[segmentIndex + 1];
    if (!a || !b) return [];
    return reversed
      ? [
          [b.lng, b.lat],
          [a.lng, a.lat],
        ]
      : [
          [a.lng, a.lat],
          [b.lng, b.lat],
        ];
  }
  return reversed ? [...seg].reverse() : seg;
}

function pathLengths(path: LngLat[]): number[] {
  const cum = [0];
  for (let i = 1; i < path.length; i++) {
    const [x1, y1] = path[i - 1];
    const [x2, y2] = path[i];
    const dx = (x2 - x1) * 111320 * Math.cos((((y1 + y2) / 2) * Math.PI) / 180);
    const dy = (y2 - y1) * 110540;
    cum.push(cum[i - 1] + Math.hypot(dx, dy));
  }
  return cum;
}

/** 按弧长比例取折线上的点 */
export function pointAtRatio(path: LngLat[], ratio: number): LngLat {
  if (path.length === 0) return [0, 0];
  if (path.length === 1) return path[0];
  const cum = pathLengths(path);
  const target = cum[cum.length - 1] * Math.min(1, Math.max(0, ratio));
  let i = 1;
  while (i < cum.length - 1 && cum[i] < target) i++;
  const segLen = cum[i] - cum[i - 1] || 1;
  const t = (target - cum[i - 1]) / segLen;
  const [x1, y1] = path[i - 1];
  const [x2, y2] = path[i];
  return [x1 + (x2 - x1) * t, y1 + (y2 - y1) * t];
}

/** 折线某比例处的方位角（度，0=北，顺时针），供方向箭头旋转 */
export function bearingAtRatio(path: LngLat[], ratio: number): number {
  if (path.length < 2) return 0;
  const a = pointAtRatio(path, Math.max(0, ratio - 0.02));
  const b = pointAtRatio(path, Math.min(1, ratio + 0.02));
  const dx = (b[0] - a[0]) * Math.cos((a[1] * Math.PI) / 180);
  const dy = b[1] - a[1];
  return (Math.atan2(dx, dy) * 180) / Math.PI;
}

/** 把直线插值的模拟位置投影成 [0, 1] 区间进度 */
export function ratioOfPos(pos: LatLng, from: LatLng, to: LatLng): number {
  const dx = to.lng - from.lng;
  const dy = to.lat - from.lat;
  const denom = dx * dx + dy * dy || 1;
  const t = ((pos.lng - from.lng) * dx + (pos.lat - from.lat) * dy) / denom;
  return Math.min(1, Math.max(0, t));
}

/** 生成 Google 地图坐标跳转链接 */
export function googleMapsUrl(lat: number, lng: number): string {
  return `https://www.google.com/maps/search/?api=1&query=${lat.toFixed(6)},${lng.toFixed(6)}`;
}
