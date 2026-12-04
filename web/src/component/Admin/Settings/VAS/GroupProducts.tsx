import {
  Box,
  DialogContent,
  FormControl,
  FormControlLabel,
  IconButton,
  Switch,
  Table,
  TableBody,
  TableContainer,
  TableHead,
  TableRow,
  Typography,
} from "@mui/material";
import { useCallback, useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { DenseFilledTextField, NoWrapCell, NoWrapTableCell, SecondaryButton, StyledTableContainerPaper } from "../../../Common/StyledComponents";
import GroupSelectionInput from "../../Common/GroupSelectionInput";
import DraggableDialog from "../../../Dialogs/DraggableDialog";
import Add from "../../../Icons/Add";
import ArrowDown from "../../../Icons/ArrowDown";
import Delete from "../../../Icons/Delete";
import Edit from "../../../Icons/Edit";
import SettingForm from "../../../Pages/Setting/SettingForm";
import { formatPrice } from "../../../../util";
import DurationSpecsEditor from "./DurationSpecsEditor";
import { GroupProduct, ProductSpec } from "./types";

export interface GroupProductsProps {
  value: string;
  onChange: (value: string) => void;
  currencySymbol?: string;
  currencyUnit?: number;
}

const newID = () => {
  if (typeof crypto !== "undefined" && "randomUUID" in crypto) {
    return crypto.randomUUID();
  }
  return `${Date.now()}-${Math.random().toString(36).slice(2)}`;
};

const parseValue = (value: string): GroupProduct[] => {
  try {
    const parsed = JSON.parse(value || "[]");
    return Array.isArray(parsed) ? parsed : [];
  } catch {
    return [];
  }
};

interface ProductDialogProps {
  open: boolean;
  onClose: () => void;
  onSave: (product: GroupProduct) => void;
  product?: GroupProduct;
  currencySymbol: string;
  currencyUnit: number;
}

const ProductDialog = ({ open, onClose, onSave, product, currencySymbol, currencyUnit }: ProductDialogProps) => {
  const { t } = useTranslation("dashboard");
  const formRef = useRef<HTMLFormElement>(null);
  const [usePoints, setUsePoints] = useState(false);
  const [values, setValues] = useState<GroupProduct>();
  const [description, setDescription] = useState("");
  const [specsEnabled, setSpecsEnabled] = useState(false);
  const [discount, setDiscount] = useState(100);
  const [specs, setSpecs] = useState<ProductSpec[]>([]);

  useEffect(() => {
    if (product) {
      setValues({ ...product });
      setUsePoints(!!product.points);
      setDescription(product.des?.join("\n") ?? "");
      setSpecsEnabled(!!product.specs_enabled && (product.specs?.length ?? 0) > 0);
      setDiscount(product.discount && product.discount > 0 ? product.discount : 100);
      setSpecs(product.specs ?? []);
    }
    if (!open) {
      setTimeout(() => {
        setValues(undefined);
        setUsePoints(false);
        setDescription("");
        setSpecsEnabled(false);
        setDiscount(100);
        setSpecs([]);
      }, 100);
    }
  }, [open, product]);

  const submit = () => {
    if (!formRef.current?.checkValidity()) {
      formRef.current?.reportValidity();
      return;
    }
    if (!values) {
      return;
    }
    const next = { ...values };
    next.chip = values.chip?.trim() ? values.chip : undefined;
    next.purchase_notice = values.purchase_notice?.trim() ? values.purchase_notice.trim() : undefined;
    // Blank = inherit global default; explicit 0 excludes this product.
    const normPercent = (v: number | undefined | null | "") =>
      v === undefined || v === null || (v as unknown as string) === ""
        ? undefined
        : Math.max(0, Math.min(100, Number(v) || 0));
    next.promotion_cash_percent = normPercent(values.promotion_cash_percent);
    next.promotion_days_percent = normPercent(values.promotion_days_percent);
    next.points = usePoints && values.points ? values.points : undefined;
    next.des = description
      .split("\n")
      .map((line) => line.trim())
      .filter(Boolean);
    // Clean the spec list: drop incomplete rows, keep the first entry per day
    // count (days double as the spec id), and only persist when enabled.
    const cleanedSpecs: ProductSpec[] = [];
    if (specsEnabled) {
      const seen = new Set<number>();
      for (const spec of specs) {
        if (!spec.days || spec.days <= 0 || spec.days > 36500 || spec.price <= 0 || seen.has(spec.days)) {
          continue;
        }
        seen.add(spec.days);
        cleanedSpecs.push({
          days: spec.days,
          label: spec.label?.trim() ? spec.label.trim() : undefined,
          price: spec.price,
          discount: spec.discount && spec.discount > 0 && spec.discount <= 100 ? spec.discount : undefined,
          points: spec.points && spec.points > 0 ? spec.points : undefined,
          promotion_cash_percent: normPercent(spec.promotion_cash_percent),
          promotion_days_percent: normPercent(spec.promotion_days_percent),
        });
      }
    }
    if (cleanedSpecs.length > 0) {
      next.specs_enabled = true;
      next.discount = discount > 0 && discount < 100 ? discount : undefined;
      next.specs = cleanedSpecs;
    } else {
      next.specs_enabled = undefined;
      next.discount = undefined;
      next.specs = undefined;
    }
    onSave(next);
    onClose();
  };

  return (
    <DraggableDialog
      title={t(product ? "settings.editGroupProduct" : "settings.addGroupProduct")}
      showActions
      showCancel
      onAccept={submit}
      dialogProps={{ open, onClose, fullWidth: true, maxWidth: "sm" }}
    >
      <DialogContent>
        {values && (
          <Box component="form" ref={formRef} sx={{ display: "flex", flexDirection: "column", gap: 2, mt: 1 }}>
            <SettingForm title={t("settings.displayName")} lgWidth={12}>
              <FormControl fullWidth>
                <DenseFilledTextField
                  value={values.name}
                  onChange={(e) => setValues({ ...values, name: e.target.value })}
                  required
                />
              </FormControl>
            </SettingForm>
            <SettingForm title={t("settings.groupId")} lgWidth={12}>
              <FormControl fullWidth>
                <GroupSelectionInput
                  value={(values.group_id ?? 0).toString()}
                  onChange={(group) => setValues({ ...values, group_id: parseInt(group) || 0 })}
                  fullWidth
                  required
                />
                <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
                  {t("settings.groupIdHelp")}
                </Typography>
              </FormControl>
            </SettingForm>
            <SettingForm title={t("settings.duration")} lgWidth={12}>
              <FormControl fullWidth>
                <DenseFilledTextField
                  value={values.time ?? 0}
                  inputProps={{ min: 1 }}
                  type="number"
                  required
                  onChange={(e) => setValues({ ...values, time: parseInt(e.target.value) || 0 })}
                />
                <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
                  {t("settings.durationSeconds")}
                </Typography>
              </FormControl>
            </SettingForm>
            <SettingForm title={t("settings.priceInUnits")} lgWidth={12}>
              <FormControl fullWidth>
                <DenseFilledTextField
                  value={values.price ?? 0}
                  inputProps={{ min: 1 }}
                  type="number"
                  required
                  onChange={(e) => setValues({ ...values, price: parseInt(e.target.value) || 0 })}
                />
                <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
                  {`${t("settings.priceInUnitsDes")} ${formatPrice(currencySymbol, values.price ?? 0, currencyUnit)}`}
                </Typography>
              </FormControl>
            </SettingForm>
            <SettingForm title={t("settings.chipLabel")} lgWidth={12}>
              <FormControl fullWidth>
                <DenseFilledTextField
                  value={values.chip ?? ""}
                  onChange={(e) => setValues({ ...values, chip: e.target.value })}
                />
                <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
                  {t("settings.chipLabelHelp")}
                </Typography>
              </FormControl>
            </SettingForm>
            <SettingForm title={t("settings.purchaseNotice")} lgWidth={12}>
              <FormControl fullWidth>
                <DenseFilledTextField
                  value={values.purchase_notice ?? ""}
                  onChange={(e) => setValues({ ...values, purchase_notice: e.target.value })}
                  multiline
                  rows={4}
                />
                <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
                  {t("settings.purchaseNoticeHelp")}
                </Typography>
              </FormControl>
            </SettingForm>
            <SettingForm title={t("promotion.productCashPercent")} lgWidth={12}>
              <FormControl fullWidth>
                <DenseFilledTextField
                  type="number"
                  inputProps={{ min: 0, max: 100, step: 1 }}
                  value={(values as any).promotion_cash_percent ?? ""}
                  onChange={(e) =>
                    setValues({ ...values, promotion_cash_percent: e.target.value === "" ? undefined : Number(e.target.value) } as any)
                  }
                />
                <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
                  {t("promotion.productCashPercentHelp")}
                </Typography>
              </FormControl>
            </SettingForm>
            <SettingForm title={t("promotion.productDaysPercent")} lgWidth={12}>
              <FormControl fullWidth>
                <DenseFilledTextField
                  type="number"
                  inputProps={{ min: 0, max: 100, step: 1 }}
                  value={(values as any).promotion_days_percent ?? ""}
                  onChange={(e) =>
                    setValues({ ...values, promotion_days_percent: e.target.value === "" ? undefined : Number(e.target.value) } as any)
                  }
                />
                <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
                  {t("promotion.productDaysPercentHelp")}
                </Typography>
              </FormControl>
            </SettingForm>
            <SettingForm title={t("settings.description")} lgWidth={12}>
              <FormControl fullWidth>
                <DenseFilledTextField
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  multiline
                  rows={6}
                />
                <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
                  {t("settings.descriptionHtmlHelp")}
                </Typography>
              </FormControl>
            </SettingForm>
            <SettingForm title={t("settings.durationSpecsTitle")} lgWidth={12}>
              <DurationSpecsEditor
                enabled={specsEnabled}
                onEnabledChange={setSpecsEnabled}
                discount={discount}
                onDiscountChange={setDiscount}
                specs={specs}
                onSpecsChange={setSpecs}
                currencySymbol={currencySymbol}
                currencyUnit={currencyUnit}
              />
            </SettingForm>
            <SettingForm lgWidth={12}>
              <FormControl>
                <FormControlLabel
                  control={<Switch checked={usePoints} onChange={(e) => setUsePoints(e.target.checked)} />}
                  label={t("settings.usePoints")}
                />
              </FormControl>
            </SettingForm>
            {usePoints && (
              <SettingForm title={t("settings.points")} lgWidth={12}>
                <FormControl fullWidth>
                  <DenseFilledTextField
                    value={values.points ?? 0}
                    inputProps={{ min: 1 }}
                    type="number"
                    required={usePoints}
                    onChange={(e) => setValues({ ...values, points: parseInt(e.target.value) || 0 })}
                  />
                  <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
                    {t("settings.pointsHelp")}
                  </Typography>
                </FormControl>
              </SettingForm>
            )}
          </Box>
        )}
      </DialogContent>
    </DraggableDialog>
  );
};

const GroupProducts = ({ value, onChange, currencySymbol = "¥", currencyUnit = 100 }: GroupProductsProps) => {
  const { t } = useTranslation("dashboard");
  const [products, setProducts] = useState<GroupProduct[]>([]);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editing, setEditing] = useState<GroupProduct>();

  useEffect(() => {
    setProducts(parseValue(value));
  }, [value]);

  const save = useCallback(
    (next: GroupProduct[]) => {
      setProducts(next);
      onChange(JSON.stringify(next));
    },
    [onChange],
  );

  const remove = useCallback(
    (id: string) => {
      save(products.filter((product) => product.id !== id));
    },
    [products, save],
  );

  const upsert = useCallback(
    (product: GroupProduct) => {
      const index = products.findIndex((item) => item.id === product.id);
      if (index >= 0) {
        const next = [...products];
        next[index] = product;
        save(next);
      } else {
        save([...products, product]);
      }
    },
    [products, save],
  );

  const move = useCallback(
    (from: number, to: number) => {
      if (from === to || to < 0 || to >= products.length) {
        return;
      }
      const next = [...products];
      const [moved] = next.splice(from, 1);
      next.splice(to, 0, moved);
      save(next);
    },
    [products, save],
  );

  const openAdd = () => {
    setEditing({
      id: newID(),
      name: "",
      group_id: 1,
      time: 0,
      price: 0,
      chip: "",
      des: [],
    });
    setDialogOpen(true);
  };

  return (
    <Box>
      <Box sx={{ display: "flex", justifyContent: "space-between", alignItems: "center", mb: 1 }}>
        <SecondaryButton variant="contained" startIcon={<Add />} onClick={openAdd}>
          {t("settings.addGroupProduct")}
        </SecondaryButton>
      </Box>

      <TableContainer component={StyledTableContainerPaper}>
        {/* tableLayout: fixed keeps a long product description from widening
            the whole table; minWidth gives phones a horizontal scroll instead
            of collapsing every column to a few characters. */}
        <Table sx={{ width: "100%", minWidth: 720, tableLayout: "fixed" }} size="small">
          <TableHead>
            <TableRow>
              {/* Explicit widths: tableLayout: fixed divides the width evenly
                  when they are missing, which left the product name (with its
                  chip badge) and the action buttons sharing 120px each. */}
              <NoWrapTableCell sx={{ width: "24%" }}>{t("settings.displayName")}</NoWrapTableCell>
              <NoWrapTableCell sx={{ width: "15%" }}>{t("settings.price")}</NoWrapTableCell>
              <NoWrapTableCell sx={{ width: "13%" }}>{t("settings.duration")}</NoWrapTableCell>
              <NoWrapTableCell sx={{ width: "22%" }}>{t("settings.description")}</NoWrapTableCell>
              <NoWrapTableCell sx={{ width: "16%" }}>{t("settings.actions")}</NoWrapTableCell>
              <NoWrapTableCell sx={{ width: 56 }} />
            </TableRow>
          </TableHead>
          <TableBody>
            {products.map((product, index) => (
              <TableRow key={product.id} hover>
                <NoWrapCell>
                  {product.name}
                  {product.chip && (
                    <Box
                      component="span"
                      sx={{
                        ml: 1,
                        px: 1,
                        py: 0.5,
                        borderRadius: 1,
                        bgcolor: "primary.main",
                        color: "primary.contrastText",
                        fontSize: "0.75rem",
                      }}
                    >
                      {product.chip}
                    </Box>
                  )}
                </NoWrapCell>
                <NoWrapCell>
                  {product.specs_enabled && (product.specs?.length ?? 0) > 0 ? (
                    <span>
                      {t("settings.specCount", { num: product.specs!.length })}
                      {product.discount && product.discount > 0 && product.discount < 100 ? (
                        <Box component="span" sx={{ ml: 1 }}>
                          {t("settings.discountTag", { num: product.discount })}
                        </Box>
                      ) : null}
                    </span>
                  ) : (
                    <>
                      {product.price > 0 && (
                        <span>{formatPrice(currencySymbol, product.price, currencyUnit)}</span>
                      )}
                      {product.points ? (
                        <span style={{ marginLeft: product.price > 0 ? 8 : 0 }}>
                          {product.points} {t("settings.pointsUnit")}
                        </span>
                      ) : null}
                    </>
                  )}
                </NoWrapCell>
                <NoWrapCell>
                  {t("application:vas.validDurationDays", { num: Math.ceil((product.time || 0) / 86400) })}
                </NoWrapCell>
                <NoWrapCell>{product.des?.join(", ")}</NoWrapCell>
                <NoWrapCell>
                  <IconButton size="small" onClick={() => { setEditing(product); setDialogOpen(true); }}>
                    <Edit fontSize="small" />
                  </IconButton>
                  <IconButton size="small" onClick={() => remove(product.id)}>
                    <Delete fontSize="small" />
                  </IconButton>
                </NoWrapCell>
                <NoWrapCell>
                  <IconButton size="small" onClick={() => move(index, index - 1)} disabled={index === 0}>
                    <ArrowDown sx={{ width: 18, height: 18, transform: "rotate(180deg)" }} />
                  </IconButton>
                  <IconButton
                    size="small"
                    onClick={() => move(index, index + 1)}
                    disabled={index === products.length - 1}
                  >
                    <ArrowDown sx={{ width: 18, height: 18 }} />
                  </IconButton>
                </NoWrapCell>
              </TableRow>
            ))}
            {products.length === 0 && (
              <TableRow>
                <NoWrapCell colSpan={6} align="center">
                  <Typography variant="caption" color="text.secondary">
                    {t("application:setting.listEmpty")}
                  </Typography>
                </NoWrapCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </TableContainer>

      <ProductDialog
        open={dialogOpen}
        onClose={() => setDialogOpen(false)}
        onSave={upsert}
        product={editing}
        currencySymbol={currencySymbol}
        currencyUnit={currencyUnit}
      />
    </Box>
  );
};

export default GroupProducts;
