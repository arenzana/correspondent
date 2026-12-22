-- Notifications through the push relay (docs/PUSH-RELAY.md). public_key is
-- the device's raw 32-byte X25519 key that notifications are sealed to (NULL
-- for app builds that don't send one: those are reached only directly).
-- bundle_id is the app that registered, sent to the relay as the APNs topic.
-- origin is the address the device registered through, the server named in
-- sealed notifications when CORRESPONDENT_PUBLIC_URL isn't set.
ALTER TABLE apns_devices ADD COLUMN public_key BLOB;
ALTER TABLE apns_devices ADD COLUMN bundle_id TEXT NOT NULL DEFAULT '';
ALTER TABLE apns_devices ADD COLUMN origin TEXT NOT NULL DEFAULT '';
