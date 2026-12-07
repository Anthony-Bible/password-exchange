import PasswordExchange

/-!
# Axiom audit

`run.sh` compiles this file and fails unless every theorem below depends on
nothing beyond `propext`, `Classical.choice` and `Quot.sound`. An unfinished
proof shows up here as the placeholder axiom; a compiler-trusting tactic shows up as `Lean.ofReduceBool`.
Every headline theorem listed in the README must appear here.
-/
open PasswordExchange

-- Bytes / AAD / frames
#print axioms u32be_roundtrip
#print axioms u32be_injective
#print axioms aad_injective
#print axioms aad_fileID_injective
#print axioms aad_wraps
#print axioms chunkAAD_injective
#print axioms chunkAAD_rejects_wrap
#print axioms frames_roundtrip
#print axioms frames_prefix
-- base64
#print axioms b64_roundtrip
#print axioms b64_malleable
-- message scheme
#print axioms msg_roundtrip
#print axioms msg_key_len_rejected
#print axioms msg_short_rejected
#print axioms msg_only_genuine_accepted
#print axioms msg_tamper_rejected
-- browser E2E scheme
#print axioms e2e_roundtrip
#print axioms e2e_only_genuine_accepted
#print axioms e2e_trailing_parts_ignored
-- file scheme
#print axioms decryptLoop_fuel_irrelevant
#print axioms stream_output_is_prefix
#print axioms file_key_len_rejected
#print axioms decrypt_rejects_wrapping_total
#print axioms encryptChunk_out_of_range
#print axioms encryptChunk_ok
#print axioms parse_rejects_zero_length
#print axioms parse_rejects_overlong
#print axioms parse_rejects_oversize
#print axioms file_roundtrip
#print axioms truncate_rejected
#print axioms extend_rejected
#print axioms reorder_rejected
#print axioms reorder_rejected_encrypted
#print axioms splice_rejected
-- non-vacuity
#print axioms toyAEAD
#print axioms toy_file_roundtrip
#print axioms toy_encryptChunk_range
#print axioms toy_msg_roundtrip
