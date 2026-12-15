/*
 * Datenmodell der öffentlichen Website.
 * Quelle: api/openapi.yaml → types/api.gen.ts (`npm run gen:api`). Hier nur Aliase und rein serverseitige Typen.
 */

import type { components } from "./api.gen";

type S = components["schemas"];

export type ContactInfo = S["ContactInfo"];
export type OpeningRange = S["OpeningRange"];
export type HoursException = S["HoursException"];
export type Hours = S["Hours"];
export type SiteSettings = S["SiteSettings"];
export type MeasurePoint = S["MeasurePoint"];
export type FormDef = S["FormDef"];

/* ---------- Collections ---------- */

export type Course = S["Course"];
export type TeamMember = S["TeamMember"];
export type Review = S["Review"];
export type Story = S["Story"];
export type Post = S["Post"];
export type GolfEvent = S["GolfEvent"];
export type ChallengeEntry = S["ChallengeEntry"];
export type Challenge = S["Challenge"];
export type Product = S["Product"];
/** Produkt, wie es an Gäste ausgeliefert wird: ohne Preis (Preise sehen nur eingeloggte Mitglieder) */
export type PublicProduct = S["PublicProduct"];
export type Collections = S["Collections"];

/* ---------- Block-Props ---------- */

export type HeroProps = S["HeroProps"];
export type MarqueeProps = S["MarqueeProps"];
export type UspProps = S["UspProps"];
export type OffersProps = S["OffersProps"];
export type ScheduleProps = S["ScheduleProps"];
export type PricingItem = S["PricingItem"];
export type PricingProps = S["PricingProps"];
export type TeamProps = S["TeamProps"];
export type ReviewsProps = S["ReviewsProps"];
export type HoursProps = S["HoursProps"];
export type StoriesProps = S["StoriesProps"];
export type InstagramProps = S["InstagramProps"];
export type BlogProps = S["BlogProps"];
export type TextMediaProps = S["TextMediaProps"];
export type StepsProps = S["StepsProps"];
export type EventsProps = S["EventsProps"];
export type LeaderboardProps = S["LeaderboardProps"];
export type GiftProps = S["GiftProps"];
export type CtaProps = S["CtaProps"];
export type ContactProps = S["ContactProps"];
export type ShopProps = S["ShopProps"];
export type GalleryProps = S["GalleryProps"];

/** Ein Abschnitt einer Seite; `type` bestimmt die Props (diskriminierte Union) */
export type Block = S["Block"];
export type Page = S["Page"];
export type SiteData = S["SiteData"];
/** SiteData für Gäste (GET /api/site): Produkte ohne Preis, ohne News */
export type PublicSiteData = S["PublicSiteData"];

/* ---------- Kontaktformular (POST /api/contact) ---------- */

export type ContactRequest = S["ContactRequest"];

/** Abgelegte Kontaktanfrage (nur Server, nicht Teil der API) */
export interface InquiryRecord {
  id: string;
  createdAt: string;
  formId: string;
  fields: Record<string, string>;
}
