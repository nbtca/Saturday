-- Restore the original schema. Removed rows cannot be reconstructed.
CREATE TABLE public.setting (
    setting varchar(10000) DEFAULT ''
);
