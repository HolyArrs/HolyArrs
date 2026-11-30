UPDATE downloaders SET
    after_import_per_type=(SELECT after_import_per_type FROM branch_saved_categories WHERE id=downloaders.id),
    category_after_import_movies=(SELECT category_after_import_movies FROM branch_saved_categories WHERE id=downloaders.id),
    category_after_import_shows=(SELECT category_after_import_shows FROM branch_saved_categories WHERE id=downloaders.id),
    category_after_import_music=(SELECT category_after_import_music FROM branch_saved_categories WHERE id=downloaders.id);
DROP TABLE branch_saved_categories;
UPDATE schema_migrations SET name='0160_plugin_download_types.sql' WHERE version=160;
