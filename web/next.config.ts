import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // Kompakte Lieferung der Bilder; die Quellen liegen lokal unter public/assets/img
  images: { formats: ["image/avif", "image/webp"] },
  // Mock-Daten werden per fs gelesen und sind für den Tracer unsichtbar: auf Vercel ausdrücklich mitliefern
  outputFileTracingIncludes: { "/**": ["./data/site.json", "./data/seed/**/*"] },
  // Mit Go-API: hochgeladene Bilder liefert die API aus (/uploads/<name>). Next liefert in Produktion keine
  // Dateien aus public/, die erst nach dem Build hinzukommen. Ohne API_URL bleibt es bei public/uploads (Mock).
  async rewrites() {
    const api = process.env.API_URL?.replace(/\/$/, "");
    if (!api) return [];
    const origin = new URL(api).origin;
    return { beforeFiles: [], afterFiles: [{ source: "/uploads/:name", destination: `${origin}/uploads/:name` }], fallback: [] };
  },
};

export default nextConfig;
