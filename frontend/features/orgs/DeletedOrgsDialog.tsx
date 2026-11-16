"use client";

import { useLocale, useTranslations } from "next-intl";
import { useRouter } from "next/navigation";
import { useState, type RefObject } from "react";
import { Dialog, DialogContent, DialogHeader, DialogTitle, DialogDescription } from "@/components/ui/Dialog";
import { SearchField } from "@/components/ui/SearchField";
import { Button } from "@/components/ui/Button";
import { PagedList } from "@/features/tools/components/PagedList";
import { cursorSource } from "@/hooks/usePagedList";
import type { Locale } from "@/i18n/config";
import { PAGE_SIZE } from "@/lib/pagination";
import { useNotify } from "@/lib/useNotify";
import { listOrganizationsPage, restoreOrganization } from "./api";
import type { Organization } from "./contract";

function DeletedOrgRow({ org, onRestored }: { org: Organization; onRestored: () => void }) {
  const t = useTranslations("orgs");
  const locale = useLocale() as Locale;
  const notify = useNotify();
  const [pending, setPending] = useState(false);
  const date = (value: string | null) =>
    value
      ? new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "short" }).format(new Date(value))
      : "";
  async function restore() {
    setPending(true);
    try {
      await restoreOrganization(org.id, locale);
      notify.success(t("restored"));
      onRestored();
    } catch (error) {
      notify.error(error);
    } finally {
      setPending(false);
    }
  }
  return (
    <li className="flex flex-col gap-3 py-4 sm:flex-row sm:items-center sm:justify-between">
      <div className="min-w-0">
        <p className="truncate font-medium" title={org.name}>
          {org.name}
        </p>
        <dl className="text-muted-foreground mt-1 text-sm">
          <div>
            <dt className="inline">{t("deletedAt")}: </dt>
            <dd className="inline">{date(org.deletedAt)}</dd>
          </div>
          <div>
            <dt className="inline">{t("purgeAfter")}: </dt>
            <dd className="inline">{date(org.purgeAfter)}</dd>
          </div>
        </dl>
      </div>
      {org.purgeStartedAt || org.ragxStatus === "deleting" ? (
        <span className="text-muted-foreground text-sm">{t("purging")}</span>
      ) : (
        <Button variant="outline" className="shrink-0" pending={pending} onClick={restore}>
          {t("restore")}
        </Button>
      )}
    </li>
  );
}

export function DeletedOrgsDialog({
  open,
  onOpenChange,
  returnFocusRef,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  returnFocusRef?: RefObject<HTMLElement | null>;
}) {
  const t = useTranslations("orgs");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const [q, setQ] = useState("");
  const [version, setVersion] = useState(0);
  const query = q.trim();
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl" returnFocusRef={returnFocusRef}>
        <DialogHeader>
          <DialogTitle>{t("deletedTitle")}</DialogTitle>
          <DialogDescription>{t("deletedDescription")}</DialogDescription>
        </DialogHeader>
        <SearchField
          framed
          value={q}
          onValueChange={setQ}
          clearLabel={common("clearSearch")}
          aria-label={t("searchLabel")}
          placeholder={t("searchPlaceholder")}
        />
        <div className="max-h-96 overflow-y-auto">
          <PagedList<Organization>
            key={`${query}:${version}`}
            source={cursorSource(listOrganizationsPage(locale, true), PAGE_SIZE.tools, query)}
            label={t("deletedTitle")}
            empty={<p className="text-muted-foreground py-4 text-sm">{t("deletedEmpty")}</p>}
            getId={(org) => org.id}
            row={(org) => (
              <DeletedOrgRow
                org={org}
                onRestored={() => {
                  setVersion((v) => v + 1);
                  router.refresh();
                }}
              />
            )}
          />
        </div>
      </DialogContent>
    </Dialog>
  );
}
