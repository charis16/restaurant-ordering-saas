-- Revert ordering locations, assignment consent, and dining sessions (Phase 4A).

DROP TABLE IF EXISTS dining_session_participants;
DROP TABLE IF EXISTS dining_sessions;
DROP TABLE IF EXISTS location_outlets;
DROP TABLE IF EXISTS ordering_locations;

DROP TYPE IF EXISTS dining_session_status;
DROP TYPE IF EXISTS location_outlet_status;
DROP TYPE IF EXISTS location_type;
