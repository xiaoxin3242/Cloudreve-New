export interface ProductSpec {
  /** Duration in days; doubles as the stable spec id. */
  days: number;
  /** Optional display label, e.g. "月付". Falls back to "${days} 天". */
  label?: string;
  /** List price in currency min units; per-spec discount wins over the SKU default. */
  price: number;
  /** Optional per-spec discount percent (1-100; 100 means no discount); falls back to the SKU default discount. */
  discount?: number;
  /** Optional points price; when absent the spec is cash-only. */
  points?: number;
  /** Optional per-spec cash commission percent; blank = inherit the SKU/global setting, 0 = excluded. */
  promotion_cash_percent?: number;
  /** Optional per-spec days commission percent; blank = inherit the SKU/global setting, 0 = excluded. */
  promotion_days_percent?: number;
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
  /** Optional HTML notice shown in the purchase dialog. */
  purchase_notice?: string;
  /** Optional SKU-level cash commission percent; blank = global default, 0 = excluded. */
  promotion_cash_percent?: number;
  /** Optional SKU-level days commission percent; blank = global default, 0 = excluded. */
  promotion_days_percent?: number;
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
  /** Optional HTML notice shown in the purchase dialog. */
  purchase_notice?: string;
  /** Optional SKU-level cash commission percent; blank = global default, 0 = excluded. */
  promotion_cash_percent?: number;
  /** Optional SKU-level days commission percent; blank = global default, 0 = excluded. */
  promotion_days_percent?: number;
}
