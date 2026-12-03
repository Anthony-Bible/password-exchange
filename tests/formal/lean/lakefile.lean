import Lake
open Lake DSL

package «password-exchange-formal» where

@[default_target]
lean_lib PasswordExchange where

lean_exe «gen-vectors» where
  root := `GenVectors
