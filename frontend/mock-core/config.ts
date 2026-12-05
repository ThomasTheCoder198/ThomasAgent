/** Tunables for the local fake core. Every value can be overridden through MOCK_CORE_* env vars. */
const DEFAULT_PORT = 8787;
const SESSION_TTL_SECONDS = 43_200;

export const mockConfig = {
  // Not 8080: the real core and `task api-test` own that port.
  port: Number(process.env.MOCK_CORE_PORT ?? DEFAULT_PORT),
  ownerEmail: process.env.MOCK_CORE_OWNER_EMAIL ?? "owner@thomas.local",
  ownerPassword: process.env.MOCK_CORE_OWNER_PASSWORD ?? "metro-wayfinding",
  // The suffix keeps synthetic data visibly synthetic in the UI (owner plate), with no mock code in the app.
  // Leading tag so the word survives truncation in the 248px owner plate.
  ownerName: process.env.MOCK_CORE_OWNER_NAME ?? "Mẫu · Thomas",
  sessionTtlSeconds: Number(process.env.MOCK_CORE_SESSION_TTL ?? SESSION_TTL_SECONDS),
  /** Where the browser reaches this fake, for the fake S3 URLs it hands out in upload tickets and download links. */
  publicUrl:
    process.env.MOCK_CORE_PUBLIC_URL ?? `http://localhost:${process.env.MOCK_CORE_PORT ?? DEFAULT_PORT}`,
  /** The web app's origin: the fake S3 answers CORS for it, like MinIO's MINIO_API_CORS_ALLOW_ORIGIN. */
  webOrigin: process.env.MOCK_CORE_WEB_ORIGIN ?? "http://localhost:3000",
  /** The browser-facing Phoenix base core would put in Inspector trace links (`CORE_PHOENIX_URL`); empty = no links. */
  phoenixUrl: process.env.MOCK_CORE_PHOENIX_URL ?? "http://localhost:16006",
  /** `MOCK_CORE_GOOGLE=off` hides the login page's Google button, like a core without Google configured. */
  googleLogin: process.env.MOCK_CORE_GOOGLE !== "off",
  /** Multiplies every scripted delay; 0 makes runs instant (handy for e2e). */
  speed: Number(process.env.MOCK_CORE_SPEED ?? 1),
} as const;

/** Scripted pacing of a run, in milliseconds before `speed` is applied. */
export const pacing = {
  /** The model's silence before its first part and after a tool returns: long enough to see the thinking row. */
  firstChunk: 900,
  reasoningWord: 38,
  textWord: 26,
  kbSearch: 620,
  kbRead: 240,
  toolCall: 900,
  betweenStations: 900,
} as const;
