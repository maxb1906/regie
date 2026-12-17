-- 1.5 : droits nouveaux de la version, puis base de connaissances (articles,
-- erreurs connues, liens avec les tickets et les CI).

UPDATE roles SET permissions = permissions || ARRAY['kb.read','kb.write','announcements.write','reports.read','reports.manage','diskkeys.read','power.use']
 WHERE name = 'technician' AND NOT ('kb.read' = ANY(permissions));
UPDATE roles SET permissions = permissions || ARRAY['kb.read','reports.read']
 WHERE name = 'readonly' AND NOT ('kb.read' = ANY(permissions));

CREATE SEQUENCE kb_seq;

CREATE TABLE kb_articles (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    ref              text NOT NULL UNIQUE,                 -- KB-000001
    kind             text NOT NULL DEFAULT 'article' CHECK (kind IN ('article','known_error')),
    title            text NOT NULL,
    body             text NOT NULL DEFAULT '',             -- Markdown (solution, procédure)
    symptoms         text NOT NULL DEFAULT '',
    cause            text NOT NULL DEFAULT '',
    workaround       text NOT NULL DEFAULT '',
    ke_status        text NOT NULL DEFAULT 'open' CHECK (ke_status IN ('open','fixed')),
    category         text NOT NULL DEFAULT '',
    tags             text[] NOT NULL DEFAULT '{}',
    public           boolean NOT NULL DEFAULT false,       -- visible au portail
    status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published')),
    source_ticket_id uuid REFERENCES tickets(id) ON DELETE SET NULL,
    views            int NOT NULL DEFAULT 0,
    helpful          int NOT NULL DEFAULT 0,
    unhelpful        int NOT NULL DEFAULT 0,
    created_by       text NOT NULL DEFAULT '',
    updated_by       text NOT NULL DEFAULT '',
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    tsv              tsvector NOT NULL DEFAULT ''
);
-- Index plein texte tenu par déclencheur (array_to_string n'est pas immuable :
-- une colonne générée est impossible).
CREATE FUNCTION kb_articles_tsv() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    NEW.tsv :=
        setweight(to_tsvector('french', coalesce(NEW.title, '')), 'A') ||
        setweight(to_tsvector('french', array_to_string(NEW.tags, ' ')), 'A') ||
        setweight(to_tsvector('french', coalesce(NEW.symptoms, '')), 'B') ||
        setweight(to_tsvector('french', coalesce(NEW.body, '') || ' ' || coalesce(NEW.workaround, '') || ' ' || coalesce(NEW.cause, '')), 'C');
    RETURN NEW;
END $$;
CREATE TRIGGER kb_articles_tsv_trg BEFORE INSERT OR UPDATE ON kb_articles FOR EACH ROW EXECUTE FUNCTION kb_articles_tsv();
CREATE INDEX kb_articles_tsv_idx ON kb_articles USING gin(tsv);
CREATE INDEX kb_articles_kind_idx ON kb_articles(kind, status);

CREATE TABLE kb_article_cis (
    article_id uuid NOT NULL REFERENCES kb_articles(id) ON DELETE CASCADE,
    ci_id      uuid NOT NULL REFERENCES cis(id) ON DELETE CASCADE,
    PRIMARY KEY (article_id, ci_id)
);

-- Tickets rattachés à un article (incidents d'une erreur connue, solution appliquée).
CREATE TABLE kb_ticket_links (
    article_id uuid NOT NULL REFERENCES kb_articles(id) ON DELETE CASCADE,
    ticket_id  uuid NOT NULL REFERENCES tickets(id) ON DELETE CASCADE,
    linked_by  text NOT NULL DEFAULT '',
    linked_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (article_id, ticket_id)
);
CREATE INDEX kb_ticket_links_ticket_idx ON kb_ticket_links(ticket_id);

-- Un vote par contact du portail et par article.
CREATE TABLE kb_votes (
    article_id uuid NOT NULL REFERENCES kb_articles(id) ON DELETE CASCADE,
    contact_id uuid NOT NULL REFERENCES contacts(id) ON DELETE CASCADE,
    helpful    boolean NOT NULL,
    PRIMARY KEY (article_id, contact_id)
);
