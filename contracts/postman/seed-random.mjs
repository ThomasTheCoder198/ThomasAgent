// Preloaded into openapi-to-postmanv2: it fills every value the spec gives no example for from Math.random,
// so a fixed seed makes `task gen` repeatable.
const SEED = 0x9e3779b9;
const INCREMENT = 0x6d2b79f5;
const UINT32_RANGE = 2 ** 32;

let state = SEED;

// mulberry32: a small, well-known 32-bit generator.
Math.random = () => {
  state = (state + INCREMENT) | 0;
  let mixed = Math.imul(state ^ (state >>> 15), 1 | state);
  mixed = (mixed + Math.imul(mixed ^ (mixed >>> 7), 61 | mixed)) ^ mixed;
  return ((mixed ^ (mixed >>> 14)) >>> 0) / UINT32_RANGE;
};
