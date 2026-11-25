export interface ProductSpec {
  /** Duration in days; doubles as the stable spec id. */
  days: number;
  /** Optional display label, e.g. "月付". Falls back to "${days} 天". */
  label?: string;
  /** List price in currency min units; per-spec discount wins over the SKU default. */
  price: number;
  /** Optional per-spec discount percent (1-99); falls back to the SKU default discount. */
  discount?: number;
  /** Optional points price; when absent the spec is cash-only. */
  points?: number;
}

export interface StorageProduct {
  id: string;
  name: string;
  size: number;
  time: number;
  price: number;
  points?: number;
  chip?: string;
  specs_enabled?: boolean;
  discount?: number;
  specs?: ProductSpec[];
}

export interface GroupProduct {
  id: string;
  name: string;
  group_id: number;
  time: number;
  price: number;
  points?: number;
  chip?: string;
  des?: string[];
  specs_enabled?: boolean;
  discount?: number;
  specs?: ProductSpec[];
}
