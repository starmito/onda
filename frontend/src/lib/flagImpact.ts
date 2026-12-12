export type ImpactKind = 'quality' | 'vram';

export function impactArrows(value: number): string {
  if (value === 0) return '';
  const count = Math.min(Math.abs(value), 3);
  const arrow = value > 0 ? '↑' : '↓';
  return arrow.repeat(count);
}

export function impactLabel(kind: ImpactKind, value: number, measured: boolean): string {
  if (value === 0) return 'Sin efecto';
  let label: string;
  if (kind === 'quality') {
    label = value > 0 ? 'Más calidad' : 'Menos calidad';
  } else {
    label = value > 0 ? 'Más VRAM' : 'Menos VRAM';
  }
  return measured ? label : `${label} (est.)`;
}
