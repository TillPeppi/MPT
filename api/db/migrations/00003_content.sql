-- Website-Inhalte (Hybrid):
--   site_settings     ein Dokument (Einstellungen + Formulare), Abschnitte werden im Admin einzeln gespeichert
--   pages             Seiten mit fester Blockliste (Layout im Code, Admin ändert nur Daten)
--   courses/products/news  echte Tabellen (Buchung, Shop, Push greifen darauf zu)
--   collection_items  übrige Sammlungen als JSONB-Einträge

-- +goose Up

CREATE TABLE site_settings (
  id         smallint PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  -- SiteSettings (name, contact, hours, seo, booking, shop, measure, appointments, recap, legal, checkup …)
  settings   jsonb NOT NULL CHECK (jsonb_typeof(settings) = 'object'),
  -- FormDef[]
  forms      jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(forms) = 'array'),
  -- Datenformat-Version von SiteData
  version    integer NOT NULL DEFAULT 1,
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER site_settings_updated_at BEFORE UPDATE ON site_settings FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE pages (
  id         text PRIMARY KEY,
  slug       text NOT NULL UNIQUE,            -- '' = Startseite
  title      text NOT NULL,
  nav        boolean NOT NULL DEFAULT false,
  seo        jsonb NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(seo) = 'object'),
  -- Block[]: {id, type, variant, hidden?, props}
  blocks     jsonb NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(blocks) = 'array'),
  sort       integer NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER pages_updated_at BEFORE UPDATE ON pages FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Kleingruppen-Kurse (wöchentlich wiederkehrende Slots)
CREATE TABLE courses (
  id                 text PRIMARY KEY DEFAULT new_id('co'),
  day                smallint NOT NULL CHECK (day BETWEEN 0 AND 6),  -- 0 = Sonntag
  start_time         time NOT NULL,
  end_time           time,
  title              text NOT NULL,
  trainer            text NOT NULL DEFAULT '',
  category           text NOT NULL DEFAULT '',
  spots              integer NOT NULL CHECK (spots >= 0),
  -- B-7: leer = offen für alle
  allowed_tariffs    text[] NOT NULL DEFAULT '{}',
  allowed_groups     text[] NOT NULL DEFAULT '{}',
  allowed_member_ids text[] NOT NULL DEFAULT '{}',
  sort               integer NOT NULL DEFAULT 0,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  CHECK (end_time IS NULL OR end_time > start_time)
);
CREATE TRIGGER courses_updated_at BEFORE UPDATE ON courses FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE INDEX courses_day_idx ON courses (day, start_time);

-- Shop-Produkte (Anfrage statt Kauf, Preise nur für eingeloggte Kunden)
CREATE TABLE products (
  id          text PRIMARY KEY DEFAULT new_id('p'),
  name        text NOT NULL,
  category    text NOT NULL DEFAULT '',
  price       numeric(10,2) NOT NULL CHECK (price >= 0),
  unit        text NOT NULL DEFAULT '',
  image       text NOT NULL DEFAULT '',
  description text NOT NULL DEFAULT '',
  -- Varianten, eine pro Zeile (wie im Admin-Formular)
  variants    text NOT NULL DEFAULT '',
  badge       text NOT NULL DEFAULT '',
  active      boolean NOT NULL DEFAULT true,
  sold_out    boolean NOT NULL DEFAULT false,
  sort        integer NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER products_updated_at BEFORE UPDATE ON products FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- News / Glocke (App + Kundenbereich)
CREATE TABLE news (
  id         text PRIMARY KEY DEFAULT new_id('nw'),
  title      text NOT NULL,
  text       text NOT NULL DEFAULT '',
  image      text NOT NULL DEFAULT '',
  link       text NOT NULL DEFAULT '',
  -- Veröffentlichung ab (Studio-Zeit Europe/Berlin); Vergangenheit = sofort sichtbar
  publish_at timestamptz NOT NULL DEFAULT now(),
  audience   text NOT NULL DEFAULT 'all' CHECK (audience IN ('all', 'group', 'members')),
  groups     text[] NOT NULL DEFAULT '{}',
  member_ids text[] NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TRIGGER news_updated_at BEFORE UPDATE ON news FOR EACH ROW EXECUTE FUNCTION set_updated_at();
CREATE INDEX news_publish_idx ON news (publish_at DESC);

-- Übrige Sammlungen: Team, Bewertungen, Erfolgsgeschichten, Blog, Golf-Events, Challenges
CREATE TABLE collection_items (
  collection text NOT NULL CHECK (collection IN ('team', 'reviews', 'stories', 'posts', 'events', 'challenges')),
  id         text NOT NULL,
  -- kompletter Eintrag inkl. id (Schema siehe openapi.yaml: TeamMember, Review, Story, Post, GolfEvent, Challenge)
  data       jsonb NOT NULL CHECK (jsonb_typeof(data) = 'object' AND data->>'id' = id),
  sort       integer NOT NULL DEFAULT 0,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (collection, id)
);
CREATE TRIGGER collection_items_updated_at BEFORE UPDATE ON collection_items FOR EACH ROW EXECUTE FUNCTION set_updated_at();
-- Blog-Slugs eindeutig (URL /blog/<slug>)
CREATE UNIQUE INDEX collection_items_post_slug_idx ON collection_items ((data->>'slug')) WHERE collection = 'posts';

-- +goose Down
DROP TABLE collection_items;
DROP TABLE news;
DROP TABLE products;
DROP TABLE courses;
DROP TABLE pages;
DROP TABLE site_settings;
