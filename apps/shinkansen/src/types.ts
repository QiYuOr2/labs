export interface Station {
  name: string;
  nameJa: string;
  lat: number;
  lng: number;
}

export interface ShinkansenLine {
  id: string;
  name: string;
  nameJa: string;
  color: string;
  maxSpeed: number;
  stations: Station[];
}

export interface SimulationConfig {
  lineId: string;
  /** 0 ~ stations.length - 2 */
  segmentIndex: number;
  /** false: 正向 (i -> i+1)，true: 反向 (i+1 -> i) */
  isReversed: boolean;
  /** 0 ~ 0.95 */
  startRatio: number;
  /** km/h */
  speedKmh: number;
  /** 上报间隔 ms，默认 1000 */
  intervalMs: number;
  /** 定位精度 m，默认 5 */
  accuracy: number;
  /** 自动点击按钮选择器，留空则不注入点击逻辑 */
  autoClickSelector: string;
  /** 控制台日志频率：每 N 次打印一次，默认 10 */
  logEveryN: number;
}

export interface ComputedMotion {
  line: ShinkansenLine;
  from: Station;
  to: Station;
  startLat: number;
  startLng: number;
  distanceKm: number;
  /** 0 ~ 359 */
  headingDeg: number;
  /** 如 “朝东北” */
  directionLabel: string;
  speedMs: number;
  /** 每个 intervalMs 的纬度增量 */
  dLatPerStep: number;
  /** 每个 intervalMs 的经度增量 */
  dLngPerStep: number;
}
