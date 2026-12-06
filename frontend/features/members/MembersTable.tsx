"use client";

import { useLocale, useTranslations } from "next-intl";

import { Pager, pagerKeyHandler } from "@/components/Pager";
import { Badge } from "@/components/ui/Badge";
import { Button } from "@/components/ui/Button";
import { InlineAlert } from "@/components/ui/InlineAlert";
import { Skeleton } from "@/components/ui/Skeleton";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/Table";
import { cursorSource, usePagedList } from "@/hooks/usePagedList";
import type { Locale } from "@/i18n/config";
import { LIST_SKELETON_ROWS, PAGE_SIZE } from "@/lib/pagination";

import { listMembersPage } from "./api";
import type { Member, MemberStatus } from "./contract";
import { MemberActions } from "./MemberActions";
import { presetFor, type Held } from "./matrix";
import { actionsFor, type Caps } from "./row-actions";

const STATUS_VARIANT = { active: "success", invited: "warning", expired: "destructive" } as const;

type Ctx = { orgId: string; held: Held; selfEmail: string | null; caps: Caps };

function StatusBadge({ status }: { status: MemberStatus }) {
  const t = useTranslations("members");
  return <Badge variant={STATUS_VARIANT[status]}>{t(`status.${status}`)}</Badge>;
}

/** The preset's name when the set matches one exactly, otherwise a count (spec 8). */
function PermissionSummary({ permissions }: { permissions: string[] }) {
  const t = useTranslations("members");
  const locale = useLocale() as Locale;
  const preset = presetFor(permissions);
  return <>{preset ? preset.label[locale] : t("permissionCount", { count: permissions.length })}</>;
}

function MailStatus({ member }: { member: Member }) {
  const t = useTranslations("members");
  if (member.status === "active") return <span aria-hidden>—</span>;
  return <>{t(`mail.${member.emailStatus}`)}</>;
}

function MemberRow({ member, ctx, onChanged }: { member: Member; ctx: Ctx; onChanged: () => void }) {
  const actions = actionsFor(member, ctx);
  return (
    <TableRow>
      <TableCell className="max-w-0 min-w-48">
        <p className="truncate font-medium" title={member.email}>
          {member.email}
        </p>
        {member.displayName && <p className="text-muted-foreground truncate text-sm">{member.displayName}</p>}
        <p className="text-muted-foreground mt-1 flex flex-wrap items-center gap-2 text-sm md:hidden">
          <StatusBadge status={member.status} />
          <PermissionSummary permissions={member.permissions} />
        </p>
      </TableCell>
      <TableCell className="hidden md:table-cell">
        <StatusBadge status={member.status} />
      </TableCell>
      <TableCell className="hidden text-sm md:table-cell">
        <PermissionSummary permissions={member.permissions} />
      </TableCell>
      <TableCell className="text-muted-foreground hidden text-sm lg:table-cell">
        <MailStatus member={member} />
      </TableCell>
      <TableCell className="w-12 text-right">
        <MemberActions
          orgId={ctx.orgId}
          member={member}
          actions={actions}
          held={ctx.held}
          onChanged={onChanged}
        />
      </TableCell>
    </TableRow>
  );
}

function SkeletonRows({ count }: { count: number }) {
  return (
    <>
      {Array.from({ length: count }, (_, i) => (
        <TableRow key={i} aria-hidden className="hover:bg-transparent">
          <TableCell colSpan={5}>
            <Skeleton className="h-10 w-full" />
          </TableCell>
        </TableRow>
      ))}
    </>
  );
}

/**
 * One page of members for the search text `q`. A new `q` or `version` goes back to the first page inside the same
 * mounted table: the rows on screen stay (dimmed) until the answer arrives, so typing never flashes a skeleton.
 */
export function MembersTable({ ctx, q, version }: { ctx: Ctx; q: string; version: number }) {
  const t = useTranslations("members");
  const common = useTranslations("common");
  const locale = useLocale() as Locale;
  const list = usePagedList(
    cursorSource(listMembersPage(ctx.orgId, locale), PAGE_SIZE.members, q),
    `${q}|${version}`,
  );
  const first = !list.settled;
  if (list.failed && list.items.length === 0) {
    return (
      <InlineAlert title={t("loadFailed")}>
        <Button variant="secondary" className="mt-3" onClick={list.retry}>
          {common("retry")}
        </Button>
      </InlineAlert>
    );
  }
  if (!first && list.items.length === 0) {
    return <p className="text-muted-foreground text-sm">{q.trim() ? t("noMatch") : t("empty")}</p>;
  }
  return (
    <div
      onKeyDown={pagerKeyHandler({ ...list, onPrev: list.prev, onNext: list.next })}
      aria-busy={list.loading || undefined}
      className="transition-opacity duration-150 aria-busy:opacity-60 motion-reduce:transition-none"
    >
      <Table aria-label={t("title")}>
        <TableHeader>
          <TableRow className="hover:bg-transparent">
            <TableHead>{t("colMember")}</TableHead>
            <TableHead className="hidden md:table-cell">{t("colStatus")}</TableHead>
            <TableHead className="hidden md:table-cell">{t("colPermissions")}</TableHead>
            <TableHead className="hidden lg:table-cell">{t("colMail")}</TableHead>
            <TableHead>
              <span className="sr-only">{t("colActions")}</span>
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {first ? (
            <SkeletonRows count={LIST_SKELETON_ROWS.first} />
          ) : (
            list.items.map((member) => (
              <MemberRow key={member.id} member={member} ctx={ctx} onChanged={list.retry} />
            ))
          )}
        </TableBody>
      </Table>
      <Pager
        page={list.page}
        canPrev={list.canPrev}
        canNext={list.canNext}
        onPrev={list.prev}
        onNext={list.next}
        loading={list.loading}
      />
    </div>
  );
}
