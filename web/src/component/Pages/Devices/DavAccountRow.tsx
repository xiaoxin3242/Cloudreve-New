import * as React from "react";
import { useEffect, useMemo } from "react";
import { IconButton, ListItemText, Menu, Skeleton, TableRow } from "@mui/material";
import { useTranslation } from "react-i18next";
import { useAppDispatch } from "../../../redux/hooks.ts";
import { NoWrapCell, SquareChip } from "../../Common/StyledComponents.tsx";
import { DavAccount, DavAccountOption } from "../../../api/setting.ts";
import FileBadge from "../../FileManager/FileBadge.tsx";
import { FileType } from "../../../api/explorer.ts";
import TimeBadge from "../../Common/TimeBadge.tsx";
import Boolset from "../../../util/boolset.ts";
import { defaultPath } from "../../../hooks/useNavigation.tsx";
import { useInView } from "react-intersection-observer";
import Eye from "../../Icons/Eye.tsx";
import { Edit } from "@mui/icons-material";
import CloudFilled from "../../Icons/CloudFilled.tsx";
import { bindMenu, bindTrigger, usePopupState } from "material-ui-popup-state/hooks";
import MoreVertical from "../../Icons/MoreVertical.tsx";
import { SquareMenuItem } from "../../FileManager/ContextMenu/ContextMenu.tsx";
import { sendDeleteDavAccount } from "../../../api/api.ts";

export interface DavAccountRowProps {
  account?: DavAccount;
  onLoad?: () => void;
  loading?: boolean;
  /** Drops the proxy and creation-time cells, matching DavAccountList's header. */
  isNarrow?: boolean;
  onAccountDeleted: (id: string) => void;
  onClick?: () => void;
  onEditClicked?: (account: DavAccount) => void;
}

const DavAccountRow = ({
  account,
  onAccountDeleted,
  onLoad,
  loading,
  isNarrow,
  onClick,
  onEditClicked,
}: DavAccountRowProps) => {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();

  const { ref, inView } = useInView({
    rootMargin: "200px 0px",
    triggerOnce: true,
    skip: !loading || !onLoad,
  });

  const actionMenuState = usePopupState({
    variant: "popover",
    popupId: "action" + account?.id,
  });

  useEffect(() => {
    if (!inView) {
      return;
    }

    if (onLoad) {
      onLoad();
    }
  }, [inView]);

  const [readOnly, proxy] = useMemo(() => {
    if (!account?.options) return [false, false] as const;
    const bs = new Boolset(account.options);
    return [bs.enabled(DavAccountOption.readonly), bs.enabled(DavAccountOption.proxy)] as const;
  }, [account?.options]);

  const { onClose, ...rest } = bindMenu(actionMenuState);

  const onEdit = () => {
    if (account) {
      onEditClicked?.(account);
    }
    onClose && onClose();
  };

  const onDelete = () => {
    if (!account?.id) {
      return;
    }

    onClose();
    dispatch(sendDeleteDavAccount(account.id));
    onAccountDeleted(account.id);
  };

  return (
    <TableRow ref={ref} hover sx={{ cursor: "pointer", height: "43px" }} onClick={onClick}>
      <NoWrapCell component="th" scope="row" sx={{ maxWidth: 0 }}>
        {/* No `my` margin here: Skeleton's text variant is ~20px tall, and an
            extra 6px top+bottom pushed the loading row to 44.5px against the
            43px data row, so the table visibly jumped once loading finished.
            The other skeletons in this row never had the margin. */}
        {loading ? <Skeleton variant={"text"} width={200} /> : account?.name}
      </NoWrapCell>
      <NoWrapCell>
        {loading ? (
          <Skeleton variant={"text"} width={100} />
        ) : (
          <FileBadge
            variant={"outlined"}
            clickable
            // DefaultButton carries minHeight: spacing(4) = 32px, which with the
            // cell's 6px vertical padding pushes the row to 44.5px — taller than
            // the 43px this table (and every other admin table) settles on, so
            // rows would visibly jump between the skeleton state and the loaded
            // state. 28px is the largest bubble that keeps the 43px rhythm
            // (measured in Chrome: 32px -> 44.5px, 28px -> 43px).
            sx={{ px: 1, minHeight: "28px" }}
            simplifiedFile={{
              path: account?.uri ?? defaultPath,
              type: FileType.folder,
            }}
          />
        )}
      </NoWrapCell>
      <NoWrapCell>
        {loading ? (
          <Skeleton variant={"text"} width={100} />
        ) : readOnly ? (
          <SquareChip icon={<Eye />} size={"small"} label={t("setting.readonlyOn")} />
        ) : (
          <SquareChip icon={<Edit />} size={"small"} label={t("setting.readonlyOff")} />
        )}
      </NoWrapCell>
      {!isNarrow && (
        <NoWrapCell>
          {loading ? (
            <Skeleton variant={"text"} width={100} />
          ) : proxy ? (
            <SquareChip
              icon={<CloudFilled />}
              sx={{
                backgroundColor: (theme) => theme.palette.primary.light,
              }}
              color={"success"}
              size={"small"}
              label={t("application:setting.proxied")}
            />
          ) : (
            t("setting.none")
          )}
        </NoWrapCell>
      )}
      {!isNarrow && (
        <NoWrapCell>
          {loading || !account ? (
            <Skeleton variant={"text"} width={100} />
          ) : (
            <TimeBadge datetime={account.created_at} variant={"inherit"} />
          )}
        </NoWrapCell>
      )}
      <NoWrapCell onClick={(e) => e.stopPropagation()}>
        {account && (
          <IconButton size={"small"} {...bindTrigger(actionMenuState)}>
            <MoreVertical fontSize={"small"} />
          </IconButton>
        )}
      </NoWrapCell>
      <Menu
        onClick={(e) => e.stopPropagation()}
        onClose={onClose}
        slotProps={{
          paper: {
            sx: {
              minWidth: 150,
            },
          },
        }}
        {...rest}
      >
        <SquareMenuItem dense onClick={onEdit}>
          <ListItemText>{t(`fileManager.edit`)}</ListItemText>
        </SquareMenuItem>
        <SquareMenuItem dense onClick={onDelete}>
          <ListItemText>{t(`fileManager.delete`)}</ListItemText>
        </SquareMenuItem>
      </Menu>
    </TableRow>
  );
};

export default DavAccountRow;
