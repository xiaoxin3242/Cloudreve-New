import {
  Box,
  FormControl,
  FormControlLabel,
  IconButton,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
} from "@mui/material";
import { useCallback } from "react";
import { useTranslation } from "react-i18next";
import {
  DenseFilledTextField,
  SecondaryButton,
  StyledTableContainerPaper,
} from "../../../Common/StyledComponents";
import Add from "../../../Icons/Add";
import Delete from "../../../Icons/Delete";
import { formatPrice } from "../../../../util";
import { discountedSpecPrice } from "../../../../api/site";
import { ProductSpec } from "./types";

export interface DurationSpecsEditorProps {
  enabled: boolean;
  onEnabledChange: (enabled: boolean) => void;
  discount: number;
  onDiscountChange: (discount: number) => void;
  specs: ProductSpec[];
  onSpecsChange: (specs: ProductSpec[]) => void;
  currencySymbol: string;
  currencyUnit: number;
}

/** Effective discount of one spec: its own rate or the SKU-level default. */
const effectiveDiscount = (spec: ProductSpec, skuDiscount: number): number =>
  spec.discount && spec.discount > 0 && spec.discount < 100 ? spec.discount : skuDiscount;

/**
 * Editor for a product's optional purchasable duration specs ("31 days /
 * monthly", "365 days / yearly"...). Specs replace the legacy "quantity ×
 * base duration" purchase dialog and are priced server-side. Each spec may
 * carry its own discount; the SKU-level discount acts as the default for
 * specs without one.
 */
const DurationSpecsEditor = ({
  enabled,
  onEnabledChange,
  discount,
  onDiscountChange,
  specs,
  onSpecsChange,
  currencySymbol,
  currencyUnit,
}: DurationSpecsEditorProps) => {
  const { t } = useTranslation("dashboard");
  const discountActive = discount > 0 && discount < 100;

  const updateSpec = useCallback(
    (index: number, patch: Partial<ProductSpec>) => {
      onSpecsChange(specs.map((spec, i) => (i === index ? { ...spec, ...patch } : spec)));
    },
    [onSpecsChange, specs],
  );

  const removeSpec = useCallback(
    (index: number) => {
      onSpecsChange(specs.filter((_, i) => i !== index));
    },
    [onSpecsChange, specs],
  );

  const addSpec = useCallback(() => {
    onSpecsChange([...specs, { days: 31, label: "", price: 0 }]);
  }, [onSpecsChange, specs]);

  return (
    <Box sx={{ display: "flex", flexDirection: "column", gap: 1.5 }}>
      <FormControl>
        <FormControlLabel
          control={<Switch checked={enabled} onChange={(e) => onEnabledChange(e.target.checked)} />}
          label={t("settings.durationSpecs")}
        />
        <Typography variant="caption" color="text.secondary">
          {t("settings.durationSpecsHelp")}
        </Typography>
      </FormControl>
      {enabled && (
        <>
          <FormControl fullWidth>
            <DenseFilledTextField
              label={t("settings.discountRate")}
              value={discount || ""}
              type="number"
              onChange={(e) => onDiscountChange(parseInt(e.target.value) || 0)}
              inputProps={{ min: 1, max: 99 }}
            />
            <Typography variant="caption" color="text.secondary" sx={{ mt: 1 }}>
              {t("settings.discountDefaultHelp")}
            </Typography>
          </FormControl>
          <TableContainer component={StyledTableContainerPaper}>
            <Table size="small" sx={{ width: "100%", tableLayout: "fixed" }}>
              <TableHead>
                <TableRow>
                  <TableCell sx={{ width: "11%", px: 1 }}>{t("settings.specDays")}</TableCell>
                  <TableCell sx={{ px: 1 }}>{t("settings.specLabel")}</TableCell>
                  <TableCell sx={{ width: "14%", px: 1 }}>{t("settings.specListPrice")}</TableCell>
                  <TableCell sx={{ width: "12%", px: 1 }}>{t("settings.specDiscount")}</TableCell>
                  <TableCell sx={{ width: "13%", px: 1 }}>{t("settings.specFinalPrice")}</TableCell>
                  <TableCell sx={{ width: "14%", px: 1 }}>{t("settings.specPointsPrice")}</TableCell>
                  <TableCell sx={{ width: "44px", px: 0.5 }} />
                </TableRow>
              </TableHead>
              <TableBody>
                {specs.map((spec, index) => {
                  const eff = effectiveDiscount(spec, discount);
                  const hasOwn = !!spec.discount && spec.discount > 0 && spec.discount < 100;
                  return (
                    <TableRow key={index} sx={{ height: 52 }}>
                      <TableCell>
                        <DenseFilledTextField
                          value={spec.days || ""}
                          type="number"
                          inputProps={{ min: 1, max: 36500 }}
                          required
                          fullWidth
                          onChange={(e) => updateSpec(index, { days: parseInt(e.target.value) || 0 })}
                        />
                      </TableCell>
                      <TableCell>
                        <DenseFilledTextField
                          value={spec.label ?? ""}
                          placeholder={t("settings.specLabelPlaceholder", { num: spec.days })}
                          fullWidth
                          onChange={(e) => updateSpec(index, { label: e.target.value })}
                        />
                      </TableCell>
                      <TableCell>
                        <DenseFilledTextField
                          value={spec.price || ""}
                          type="number"
                          inputProps={{ min: 1 }}
                          required
                          fullWidth
                          onChange={(e) => updateSpec(index, { price: parseInt(e.target.value) || 0 })}
                        />
                      </TableCell>
                      <TableCell>
                        <Tooltip
                          title={
                            hasOwn
                              ? t("settings.specDiscountOwn")
                              : discountActive
                                ? t("settings.specDiscountInherit", { num: discount })
                                : t("settings.specDiscountNone")
                          }
                          enterDelay={300}
                        >
                          <Box>
                            <DenseFilledTextField
                              value={spec.discount ?? ""}
                              placeholder={discountActive ? String(discount) : t("settings.specDiscountNone")}
                              type="number"
                              inputProps={{ min: 1, max: 99 }}
                              fullWidth
                              onChange={(e) =>
                                updateSpec(index, {
                                  discount: parseInt(e.target.value) || undefined,
                                })
                              }
                            />
                          </Box>
                        </Tooltip>
                      </TableCell>
                      <TableCell>
                        {spec.price > 0 && eff > 0 && eff < 100 ? (
                          <Tooltip title={t("settings.specFinalPrice")}>
                            <Typography
                              noWrap
                              variant="caption"
                              color="primary"
                              sx={{ display: "block", maxWidth: "100%" }}
                            >
                              {formatPrice(currencySymbol, discountedSpecPrice(spec.price, eff), currencyUnit)}
                            </Typography>
                          </Tooltip>
                        ) : (
                          <Typography noWrap variant="caption" color="text.secondary" sx={{ display: "block", maxWidth: "100%" }}>
                            {formatPrice(currencySymbol, spec.price, currencyUnit)}
                          </Typography>
                        )}
                      </TableCell>
                      <TableCell>
                        <DenseFilledTextField
                          value={spec.points ?? ""}
                          type="number"
                          inputProps={{ min: 1 }}
                          fullWidth
                          onChange={(e) =>
                            updateSpec(index, { points: parseInt(e.target.value) || undefined })
                          }
                        />
                      </TableCell>
                      <TableCell>
                        <IconButton size="small" onClick={() => removeSpec(index)}>
                          <Delete fontSize="small" />
                        </IconButton>
                      </TableCell>
                    </TableRow>
                  );
                })}
                {specs.length === 0 && (
                  <TableRow>
                    <TableCell colSpan={7} align="center">
                      <Typography variant="caption" color="text.secondary">
                        {t("application:setting.listEmpty")}
                      </Typography>
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
          </TableContainer>
          <Box>
            <SecondaryButton variant="contained" startIcon={<Add />} onClick={addSpec}>
              {t("settings.addSpec")}
            </SecondaryButton>
            <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 1 }}>
              {t("settings.specsSubmitHelp")}
            </Typography>
          </Box>
        </>
      )}
    </Box>
  );
};

export default DurationSpecsEditor;
