import PasswordExchange

/-!
# Golden vectors

`lake exe gen-vectors` prints JSON computed by *running the Lean model*. The Go
differential tests (`file_encryption_formal_test.go`, `service_formal_test.go`)
check the Go code produces the same bytes, so the model and the code cannot
drift apart silently on the deterministic parts: u32, AAD, frame prefix,
base64url, and the pre-AEAD frame rejections. Bytes are lowercase hex.
-/
open PasswordExchange

def hexDigit (n : Nat) : Char :=
  if n < 10 then Char.ofNat (48 + n) else Char.ofNat (87 + n)

def hex (b : Bytes) : String :=
  String.join (b.map fun x => String.ofList [hexDigit (x.toNat / 16), hexDigit (x.toNat % 16)])

def jstr (s : String) : String :=
  "\"" ++ String.join (s.toList.map fun c =>
    if c = '"' then "\\\"" else if c = '\\' then "\\\\"
    else if c = '\n' then "\\n" else if c = '\r' then "\\r" else c.toString) ++ "\""

def ascii (b : Bytes) : String := String.ofList (b.map fun x => Char.ofNat x.toNat)
def bytesOf (s : String) : Bytes := s.toList.map fun c => UInt8.ofNat c.toNat

def obj (fields : List (String × String)) : String :=
  "{" ++ ", ".intercalate (fields.map fun (k, v) => jstr k ++ ": " ++ v) ++ "}"

def arr (xs : List String) : String :=
  "[\n    " ++ ",\n    ".intercalate xs ++ "\n  ]"

def u32Cases : List Nat :=
  [0, 1, 255, 256, 65535, 65536, 2^24, 2^31, 2^32 - 1, 2^32, 2^32 + 1, 2^33 + 7]

def aadCases : List (Nat × Nat × String) :=
  [(1, 1, "c34"), (2, 3, "abc-def"), (1, 1, ""), (2^32 - 1, 2^32 - 1, "f"),
   (2^32 + 1, 1, ""), (7, 2^32 + 7, "wrap")]

def frameBodies : List Bytes :=
  [[], [0], List.replicate 28 0xab, (List.range 300).map UInt8.ofNat]

def b64EncCases : List Bytes :=
  [[], [0], [255], [0xfb], [0xfb, 0xff], [1, 2, 3], [0xfb, 0xef, 0xbe, 0xef], bytesOf "hello",
   (List.range 256).map UInt8.ofNat]

def b64DecCases : List String :=
  ["", "QQ==", "QR==", "Q\rQ==", "QUJD", "QUJD\nREVG", "\r\n", "-_8=", "-_-_",
   "QQ", "QQ=", "Q===", "QQ==QQ==", "+/8=", "QUJ", "QU=D", "Q Q=="]

/-- Frame streams that are rejected before any AEAD call, so the answer is the
same whatever the AEAD: (name, input, maxFrame). -/
def rejectCases : List (String × Bytes × Nat) :=
  [("prefix_1_byte", [0], 1000),
   ("prefix_3_bytes", [0, 0, 1], 1000),
   ("zero_length", u32be 0 ++ List.replicate 40 0, 1000),
   ("overlong", u32be 100 ++ List.replicate 40 0, 1000),
   ("oversize", u32be 50 ++ List.replicate 50 0, 40),
   ("body_under_28", u32be 27 ++ List.replicate 27 0, 1000)]

def main : IO Unit := do
  let u32 := u32Cases.map fun n => obj [("n", toString n), ("hex", jstr (hex (u32be n)))]
  let aads := aadCases.map fun (i, t, f) =>
    obj [("idx", toString i), ("total", toString t), ("fileID", jstr f),
         ("hex", jstr (hex (aad i t (bytesOf f))))]
  let frames := frameBodies.map fun b =>
    obj [("body", jstr (hex b)), ("frame", jstr (hex (encodeFrame b)))]
  let enc := b64EncCases.map fun b => obj [("bytes", jstr (hex b)), ("b64", jstr (ascii (b64enc b)))]
  let dec := b64DecCases.map fun s =>
    match b64dec (bytesOf s) with
    | some b => obj [("b64", jstr s), ("ok", "true"), ("bytes", jstr (hex b))]
    | none => obj [("b64", jstr s), ("ok", "false")]
  let rej := rejectCases.map fun (name, input, mf) =>
    let (written, res) := decryptStream toyAEAD toyKey toyFileID 1 mf input
    let ok := match res with | .ok _ => "true" | .error _ => "false"
    obj [("name", jstr name), ("input", jstr (hex input)), ("maxFrame", toString mf),
         ("totalChunks", "1"), ("ok", ok), ("written", jstr (hex written))]
  IO.println ("{\n  \"u32be\": " ++ arr u32 ++ ",\n  \"aad\": " ++ arr aads ++
    ",\n  \"frames\": " ++ arr frames ++ ",\n  \"b64enc\": " ++ arr enc ++
    ",\n  \"b64dec\": " ++ arr dec ++ ",\n  \"frameRejects\": " ++ arr rej ++ "\n}")
