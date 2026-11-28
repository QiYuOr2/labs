import type { ComputedMotion, ShinkansenLine, SimulationConfig, Station } from '../types';

const toRad = (deg: number) => (deg * Math.PI) / 180;
const toDeg = (rad: number) => (rad * 180) / Math.PI;

/** 球面距离（Haversine），单位 km */
export function calcDistanceKm(a: Station, b: Station): number {
  const R = 6371;
  const dLat = toRad(b.lat - a.lat);
  const dLng = toRad(b.lng - a.lng);
  const h =
    Math.sin(dLat / 2) ** 2 +
    Math.cos(toRad(a.lat)) * Math.cos(toRad(b.lat)) * Math.sin(dLng / 2) ** 2;
  return 2 * R * Math.asin(Math.sqrt(h));
}

/** 初始方位角（Bearing），0 ~ 359 */
export function calcHeadingDeg(a: Station, b: Station): number {
  const lat1 = toRad(a.lat);
  const lat2 = toRad(b.lat);
  const dLng = toRad(b.lng - a.lng);
  const y = Math.sin(dLng) * Math.cos(lat2);
  const x = Math.cos(lat1) * Math.sin(lat2) - Math.sin(lat1) * Math.cos(lat2) * Math.cos(dLng);
  return (toDeg(Math.atan2(y, x)) + 360) % 360;
}

const DIRECTION_LABELS = [
  '朝北',
  '朝东北',
  '朝东',
  '朝东南',
  '朝南',
  '朝西南',
  '朝西',
  '朝西北',
] as const;

export function headingToChinese(deg: number): string {
  return DIRECTION_LABELS[Math.round(deg / 45) % 8];
}

export function computeMotion(line: ShinkansenLine, config: SimulationConfig): ComputedMotion {
  const sA = line.stations[config.segmentIndex];
  const sB = line.stations[config.segmentIndex + 1];
  const from = config.isReversed ? sB : sA;
  const to = config.isReversed ? sA : sB;

  const startLat = from.lat + (to.lat - from.lat) * config.startRatio;
  const startLng = from.lng + (to.lng - from.lng) * config.startRatio;
  const distanceKm = calcDistanceKm(from, to);
  const headingDeg = calcHeadingDeg(from, to);
  const speedMs = config.speedKmh / 3.6;
  const stepMeters = speedMs * (config.intervalMs / 1000);
  const rad = toRad(headingDeg);
  const dLatPerStep = (stepMeters * Math.cos(rad)) / 111320;
  const dLngPerStep = (stepMeters * Math.sin(rad)) / (111320 * Math.cos(toRad(startLat)));

  return {
    line,
    from,
    to,
    startLat,
    startLng,
    distanceKm,
    headingDeg,
    directionLabel: headingToChinese(headingDeg),
    speedMs,
    dLatPerStep,
    dLngPerStep,
  };
}
