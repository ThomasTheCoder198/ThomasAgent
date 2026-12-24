"use client";

import { Trash2 } from "lucide-react";
import { useLocale, useTranslations } from "next-intl";
import { usePathname, useRouter } from "next/navigation";
import { useRef, useState } from "react";

import { LineDots } from "@/components/LineDots";
import { Button } from "@/components/ui/Button";
import type { ViewOnly } from "@/features/chat/view-only";
import { deleteConversation } from "@/features/chat/api";
import { conversationRoute } from "@/features/chat/contract";
import { ConfirmDelete } from "@/components/ConfirmDelete";
import { NEW_CHAT_ROUTE } from "@/features/orgs/contract";
import type { Locale } from "@/i18n/config";
import { cn } from "@/lib/cn";
import { useCan } from "@/lib/permissions/useCan";

import { NavLink } from "./NavLink";
import { recentCreator, type RecentItem } from "./recents";
import { rowLink } from "./sidebar-style";

type Props = {
  item: RecentItem;
  /** The row's visible name: the title, or the "untitled" label. */
  title: string;
  activeHref: string;
  /** The signed-in user; without it no row is known to be theirs, so only `conversations.delete` offers deletion. */
  viewerId: string | undefined;
  /** Rows can only be deleted inside an org. */
  orgId: string | undefined;
  onDeleted: (id: string) => void;
};

/** The creator's name, or what the source is when no member made it (widget visitor, MCP key). */
function creatorLabel(creator: ViewOnly, t: ReturnType<typeof useTranslations<"shell">>): string {
  if (creator.kind === "member") return creator.name;
  if (creator.kind === "widget") return t("recentByWidget");
  if (creator.kind === "mcp") return t("recentByMcp");
  return t("recentByUnknown");
}

type DeleteProps = Pick<Props, "item" | "title" | "orgId" | "onDeleted">;

/** The trash button and its confirmation. Hidden until hover or focus inside the row; muted but present on touch. */
function DeleteRecent({ item, title, orgId, onDeleted }: DeleteProps) {
  const t = useTranslations("shell");
  const locale = useLocale() as Locale;
  const router = useRouter();
  const pathname = usePathname();
  const triggerRef = useRef<HTMLButtonElement>(null);
  const [confirming, setConfirming] = useState(false);

  async function remove() {
    if (!orgId) return;
    await deleteConversation(orgId, item.id, locale);
    onDeleted(item.id);
    if (pathname === conversationRoute(item.id)) {
      router.push(NEW_CHAT_ROUTE);
      router.refresh();
    }
  }

  return (
    <>
      <Button
        ref={triggerRef}
        type="button"
        variant="ghost"
        size="icon-sm"
        aria-label={t("deleteConversation", { title })}
        onClick={() => setConfirming(true)}
        className={cn(
          "text-destructive hover:text-destructive absolute top-1/2 right-1 -translate-y-1/2 max-md:right-0.5",
          "opacity-0 group-focus-within/recent:opacity-100 group-hover/recent:opacity-100 focus-visible:opacity-100",
          "max-md:opacity-70 pointer-coarse:opacity-70",
        )}
      >
        <Trash2 aria-hidden />
      </Button>
      {confirming && (
        <ConfirmDelete
          onOpenChange={setConfirming}
          title={t("deleteConversationTitle")}
          body={t("deleteConversationBody", { title })}
          successMessage={t("deleteConversationDone")}
          onConfirm={remove}
          returnFocusRef={triggerRef}
        />
      )}
    </>
  );
}

/**
 * One Recent row: the link, and beside it (not inside it) the delete button, so a control never sits in a link. The
 * viewer's own conversation can always be deleted (they hold chat.use to see it at all); someone else's needs
 * `conversations.delete`.
 */
export function RecentRow({ item, title, activeHref, viewerId, orgId, onDeleted }: Props) {
  const t = useTranslations("shell");
  const mayDeleteOthers = useCan("conversations.delete");
  const creator = viewerId ? recentCreator(item, viewerId) : undefined;
  const own = Boolean(viewerId) && !creator;
  const canDelete = Boolean(orgId) && (own || mayDeleteOthers);

  return (
    <li className="group/recent relative">
      <NavLink
        href={conversationRoute(item.id)}
        match="exact"
        serverPath={activeHref}
        className={cn(
          rowLink,
          "grid grid-cols-[1fr_auto] gap-2 px-3",
          // The delete button lies over the link but outside it, so the link's own hover ends on the button.
          "not-aria-[current=page]:group-hover/recent:bg-sidebar-accent/60",
          creator && "py-1.5",
          canDelete && "pr-10 max-md:pr-13",
        )}
      >
        <span className="flex min-w-0 flex-col">
          <span className={cn("truncate", !item.title.trim() && "text-muted-foreground")} title={title}>
            {title}
          </span>
          {creator && (
            <span className="text-muted-foreground text-caption truncate leading-snug">
              {creatorLabel(creator, t)}
            </span>
          )}
        </span>
        <LineDots lines={item.lines} />
      </NavLink>
      {canDelete && <DeleteRecent item={item} title={title} orgId={orgId} onDeleted={onDeleted} />}
    </li>
  );
}
