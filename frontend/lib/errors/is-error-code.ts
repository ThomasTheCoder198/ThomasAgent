import { errorDefinitions, type ErrorCode } from "./codes.gen";

/** Own keys only: `in` and a bare lookup would accept "constructor" and other prototype names as codes. */
export const isErrorCode = (value: string): value is ErrorCode => Object.hasOwn(errorDefinitions, value);
