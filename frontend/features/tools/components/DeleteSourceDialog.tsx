"use client";
import { useState } from "react";
import { useRouter } from "next/navigation";
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogTitle,
  AlertDialogTrigger,
} from "@/components/ui/AlertDialog";
import { Button } from "@/components/ui/Button";
import { useNotify } from "@/lib/useNotify";
import { TOOLS_ROUTE } from "../contract";

type Props = {
  triggerLabel: string;
  title: string;
  body: string;
  cancelLabel: string;
  deletedMessage: string;
  onDelete: () => Promise<unknown>;
};

/** Confirms deleting a tool source (App, MCP server), then returns to the Tools index. */
export function DeleteSourceDialog({
  triggerLabel,
  title,
  body,
  cancelLabel,
  deletedMessage,
  onDelete,
}: Props) {
  const router = useRouter(),
    notify = useNotify();
  const [open, setOpen] = useState(false),
    [pending, setPending] = useState(false);
  async function remove() {
    if (pending) return;
    setPending(true);
    try {
      await onDelete();
      notify.success(deletedMessage);
      setOpen(false);
      router.push(TOOLS_ROUTE);
      router.refresh();
    } catch (error) {
      notify.error(error);
    } finally {
      setPending(false);
    }
  }
  return (
    <AlertDialog
      open={open}
      onOpenChange={(value) => {
        if (!pending) setOpen(value);
      }}
    >
      <AlertDialogTrigger asChild>
        <Button variant="outline" className="text-destructive">
          {triggerLabel}
        </Button>
      </AlertDialogTrigger>
      <AlertDialogContent className="overflow-y-auto">
        <AlertDialogTitle className="break-words">{title}</AlertDialogTitle>
        <AlertDialogDescription>{body}</AlertDialogDescription>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={pending}>{cancelLabel}</AlertDialogCancel>
          <Button variant="destructive" pending={pending} onClick={() => void remove()}>
            {triggerLabel}
          </Button>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
