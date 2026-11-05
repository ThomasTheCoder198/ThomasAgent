"use client";

import { Loader2, Search, X } from "lucide-react";
import { useRef, type ComponentProps } from "react";

import { Button } from "./Button";
import { Input } from "./Input";

type Props = Omit<ComponentProps<typeof Input>, "value" | "onChange" | "type"> & {
  value: string;
  onValueChange: (value: string) => void;
  clearLabel: string;
  busy?: boolean;
};

/** A flat menu row: focus belongs to the whole field, with no nested input outline. */
export function SearchField({ value, onValueChange, clearLabel, busy, ...props }: Props) {
  const input = useRef<HTMLInputElement>(null);
  return (
    <div className="focus-within:ring-brand flex min-h-10 items-center gap-2 rounded-sm px-3 focus-within:ring-2 focus-within:ring-inset max-md:min-h-11">
      <Search aria-hidden className="text-muted-foreground size-4 shrink-0" />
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
