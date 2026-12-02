-- The program that runs the apps on each node is the deployer, no longer the agent (2026-12-02: plain names). The
-- actor kind in event rows follows it. No row has an actor yet, because M1 writes no events, so the new check holds.
-- 0001_initial.sql still says agent in this check and in one comment: applied files never change.
ALTER DOMAIN actor DROP CONSTRAINT actor_check;
ALTER DOMAIN actor ADD CONSTRAINT actor_check CHECK (VALUE ~ '^((user|runner|deployer):[1-9][0-9]*|worker|api)$');
