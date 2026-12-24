/** Display-name rules shared by organizations and Knowledge Bases (core and ragx: trimmed, bounded, no control characters). */
const CONTROL_CHARACTERS = /[\u0000-\u001f\u007f-\u009f]/;

export type NameProblem = "required" | "tooLong" | "invalid";

/** Length as core counts it: Unicode code points, not UTF-16 units. */
export const runeLength = (text: string) => [...text].length;

export function validateDisplayName(raw: string, maxLength: number): NameProblem | null {
  const name = raw.trim();
  if (name === "") return "required";
  if (runeLength(name) > maxLength) return "tooLong";
  if (CONTROL_CHARACTERS.test(name)) return "invalid";
  return null;
}
