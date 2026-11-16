"use client";

import { Loader2, Search, X } from "lucide-react";
import { useRef, type ComponentProps } from "react";

import { cn } from "@/lib/cn";

import { Button } from "./Button";
import { Input } from "./Input";

type Props = Omit<ComponentProps<typeof Input>, "value" | "onChange" | "type"> & {
  value: string;
  onValueChange: (value: string) => void;
  clearLabel: string;
  busy?: boolean;
  /** Draws the field's own stroke for use on a page; without it the field is a flat row inside a menu. */
  framed?: boolean;
};

/**
 * One search field for menus (flat) and pages (`framed`). Focus is quiet on purpose (owner 2026-11-11): the stroke
 * and the glass turn to ink, with no violet ring; the caret already says where typing goes.
 */
export function SearchField({ value, onValueChange, clearLabel, busy, framed, className, ...props }: Props) {
  const input = useRef<HTMLInputElement>(null);
  return (
    <div
      className={cn(
        "group/search flex min-h-10 items-center gap-2 rounded-sm px-3 max-md:min-h-11",
        framed &&
          "border-input bg-field focus-within:border-foreground border transition-colors duration-150",
        className,
      )}
    >
      <Search
        aria-hidden
        className="text-muted-foreground group-focus-within/search:text-foreground size-4 shrink-0 transition-colors duration-150"
      />
      <Input
        {...props}
        ref={input}
        type="search"
        value={value}
        onChange={(event) => onValueChange(event.target.value)}
        className="h-10 flex-1 rounded-none border-0 bg-transparent px-0 shadow-none focus-visible:border-transparent focus-visible:ring-0 [&::-webkit-search-cancel-button]:appearance-none"
      />
      {busy && (
        <Loader2
          aria-hidden
          className="text-muted-foreground size-4 shrink-0 animate-spin motion-reduce:animate-none"
        />
      )}
      {value && (
        <Button
          variant="ghost"
          size="icon-sm"
          aria-label={clearLabel}
          onClick={() => {
            onValueChange("");
            input.current?.focus();
          }}
        >
          <X aria-hidden className="size-4" />
        </Button>
      )}
    </div>
  );
}
