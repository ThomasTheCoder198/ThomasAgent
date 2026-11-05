import type { Model } from "@/features/registry/types";

type Props = { model: Model; providerNames: Readonly<Record<string, string>> };

/**
 * A model's name with its provider and ref beneath. Providers often list the same display name (every OpenAI-shaped
 * gateway has a "GPT-5 mini"), so the provider is what tells the rows apart (FB-6 D7).
 */
export function ModelRowText({ model, providerNames }: Props) {
  const provider = providerNames[model.providerId];
  return (
    <span className="min-w-0 flex-1">
      <span className="block truncate">{model.displayName}</span>
      <span className="text-muted-foreground flex min-w-0 items-baseline gap-1.5 text-xs">
        {provider && <span className="shrink-0 font-medium">{provider}</span>}
        <span className="tabular truncate font-mono">{model.modelRef}</span>
      </span>
    </span>
  );
}
