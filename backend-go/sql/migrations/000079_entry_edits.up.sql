-- Historial de ediciones de una entrada: lo que decía antes de cada cambio,
-- quién la editó y si lo hizo un super admin. El tope (2) se cuenta aquí.
CREATE TABLE entry_edits (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  entry_id UUID NOT NULL REFERENCES entries(id) ON DELETE CASCADE,
  editor_id UUID NOT NULL REFERENCES users(id),
  by_super_admin BOOLEAN NOT NULL DEFAULT false,
  content_before TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX idx_entry_edits_entry ON entry_edits(entry_id, created_at);
