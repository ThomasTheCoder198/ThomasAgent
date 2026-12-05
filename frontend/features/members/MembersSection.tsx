"use client";

import { UserPlus } from "lucide-react";
import { useTranslations } from "next-intl";
import { useEffect, useMemo, useState } from "react";

import { Button } from "@/components/ui/Button";
import { SearchField } from "@/components/ui/SearchField";
import { LIST_SEARCH_DEBOUNCE_MS } from "@/lib/pagination";
import { useAccess, useCan } from "@/lib/permissions/useCan";

import { MemberDialog } from "./MemberDialog";
import { MembersTable } from "./MembersTable";

type Props = {
  orgId: string;
  /** The signed-in user's email, so their own row has no actions (a member cannot edit or remove themself). */
  selfEmail: string | null;
};

function useDebounced(value: string): string {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const id = setTimeout(() => setDebounced(value), LIST_SEARCH_DEBOUNCE_MS);
    return () => clearTimeout(id);
  }, [value]);
  return debounced;
}

/**
 * Settings → org → Members: the table, search, and (with `members.create`) the invite dialog. What the viewer can
 * tick comes from their own permission set; the platform admin is bound by none of the delegation rules.
 */
export function MembersSection({ orgId, selfEmail }: Props) {
  const t = useTranslations("members");
  const common = useTranslations("common");
  const access = useAccess();
  const canCreate = useCan("members.create");
  const canUpdate = useCan("members.update");
  const canDelete = useCan("members.delete");
  const [query, setQuery] = useState("");
  const [inviting, setInviting] = useState(false);
  const [version, setVersion] = useState(0);
  const q = useDebounced(query);
  const held = useMemo(
    () => (access.isPlatformAdmin ? null : new Set(access.permissions)),
    [access.isPlatformAdmin, access.permissions],
  );
  const ctx = {
    orgId,
    held,
    selfEmail,
    caps: { update: canUpdate, create: canCreate, delete: canDelete },
  };
  return (
    <section aria-labelledby="members-title" className="flex flex-col gap-4">
      <header className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-0">
          <h2 id="members-title" className="text-lg font-semibold tracking-tight">
            {t("title")}
          </h2>
          <p className="text-muted-foreground text-sm">{t("subtitle")}</p>
        </div>
        {canCreate && (
          <Button onClick={() => setInviting(true)}>
            <UserPlus aria-hidden />
            {t("invite")}
          </Button>
        )}
      </header>
      <SearchField
        framed
        value={query}
        onValueChange={setQuery}
        clearLabel={common("clearSearch")}
        placeholder={t("searchPlaceholder")}
        aria-label={t("search")}
      />
      <MembersTable key={`${orgId}|${q}|${version}`} ctx={ctx} q={q} />
      {inviting && (
        <MemberDialog
          orgId={orgId}
          held={held}
          onOpenChange={setInviting}
          onSaved={() => setVersion((v) => v + 1)}
        />
      )}
    </section>
  );
}
