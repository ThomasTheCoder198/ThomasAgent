import { PERMISSION_CODES, REQUIRES, type PermissionCode } from "./catalog.gen.ts";

const CODE_SEPARATOR = ".";
const READ_ACTION = "read";

const KNOWN: ReadonlySet<string> = new Set(PERMISSION_CODES);

export class UnknownPermissionError extends Error {
  // A plain field, not a parameter property: mock-core runs this file under Node's strip-only TypeScript mode.
  readonly code: string;

  constructor(code: string) {
    super(`unknown permission code: ${code}`);
    this.name = "UnknownPermissionError";
    this.code = code;
  }
}

function impliedRead(code: PermissionCode): PermissionCode | null {
  const [group, action] = code.split(CODE_SEPARATOR);
  if (action === READ_ACTION) return null;
  const read = `${group}${CODE_SEPARATOR}${READ_ACTION}`;
  return KNOWN.has(read) ? (read as PermissionCode) : null;
}

/** Mirrors core's permission.Normalize: adds each group's read and the explicit requires, transitively. */
export function normalize(codes: readonly string[]): PermissionCode[] {
  const set = new Set<PermissionCode>();
  const queue: PermissionCode[] = [];
  for (const code of codes) {
    if (!KNOWN.has(code)) throw new UnknownPermissionError(code);
    queue.push(code as PermissionCode);
  }
  for (let code = queue.pop(); code !== undefined; code = queue.pop()) {
    if (set.has(code)) continue;
    set.add(code);
    queue.push(...(REQUIRES[code] ?? []));
    const read = impliedRead(code);
    if (read) queue.push(read);
  }
  return PERMISSION_CODES.filter((code) => set.has(code)).sort();
}

export function can(set: Iterable<string>, code: PermissionCode): boolean {
  for (const held of set) if (held === code) return true;
  return false;
}
