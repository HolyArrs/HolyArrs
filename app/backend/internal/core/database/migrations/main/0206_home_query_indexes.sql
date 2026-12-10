-- Partial indexes for Home coming-soon movie release dates and just-arrived
-- main files so large Libraries avoid scanning every title or sorting every file.
CREATE INDEX titles_cinema_date ON titles(cinema_date) WHERE cinema_date IS NOT NULL;
CREATE INDEX titles_digital_date ON titles(digital_date) WHERE digital_date IS NOT NULL;
CREATE INDEX titles_physical_date ON titles(physical_date) WHERE physical_date IS NOT NULL;
CREATE INDEX files_arrivals ON files(added_at DESC) WHERE state = 'present' AND role = 'main';
