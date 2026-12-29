-- Healthy and diet filters (#39): what's in a serving, and which diets a dish fits.
ALTER TABLE catalog.menu_items
    ADD COLUMN calories  integer  CHECK (calories BETWEEN 0 AND 5000),
    ADD COLUMN protein_g smallint CHECK (protein_g BETWEEN 0 AND 300),
    ADD COLUMN diet_tags text[] NOT NULL DEFAULT '{}'
        CHECK (diet_tags <@ ARRAY['vegan', 'jain', 'no_onion_garlic', 'high_protein', 'low_oil']);

-- Search filters by tag and by calories, always within the nearby restaurants.
CREATE INDEX menu_items_diet_tags ON catalog.menu_items USING gin (diet_tags) WHERE diet_tags <> '{}';
CREATE INDEX menu_items_calories ON catalog.menu_items (restaurant_id, calories) WHERE calories IS NOT NULL;
