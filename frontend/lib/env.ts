import { z } from "zod";

const schema = z.object({
  WEB_CORE_URL: z.url().default("http://localhost:8080"),
  WEB_CORE_PUBLIC_URL: z.url().optional(),
});

export const env = schema.parse({
  WEB_CORE_URL: process.env.WEB_CORE_URL,
  WEB_CORE_PUBLIC_URL: process.env.WEB_CORE_PUBLIC_URL,
});
