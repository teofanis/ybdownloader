#!/usr/bin/env bash
# Packages the built macOS app as a DMG, signing and notarizing it when the
# Apple secrets are available. See apps/desktop/build/README.md.
#
# Usage: package-macos.sh <path/to/App.app> <path/to/output.dmg>
#
# No APPLE_CERTIFICATE        -> unsigned DMG
# No APPLE_NOTARY_USER        -> signed, but macOS still warns on first launch
# All APPLE_* variables set   -> signed, notarized and stapled
set -euo pipefail

app=$1
dmg=$2
entitlements="$(cd "$(dirname "$0")/.." && pwd)/apps/desktop/build/darwin/entitlements.plist"

report() { # tells the workflow whether the release is notarized
  if [ -n "${GITHUB_OUTPUT:-}" ]; then echo "notarized=$1" >>"$GITHUB_OUTPUT"; fi
}

create_dmg() {
  hdiutil create -volname "$(basename "$app" .app)" -srcfolder "$app" -ov -format UDZO "$dmg"
}

[ -d "$app" ] || { echo "::error::App not found: $app"; exit 1; }

if [ -z "${APPLE_CERTIFICATE:-}" ]; then
  echo "::warning::APPLE_CERTIFICATE is not set, building an unsigned DMG"
  create_dmg
  report false
  exit 0
fi
: "${APPLE_CERTIFICATE_PASSWORD:?is required when APPLE_CERTIFICATE is set}"
: "${APPLE_TEAM_ID:?is required when APPLE_CERTIFICATE is set}"
if [ -n "${APPLE_NOTARY_USER:-}" ]; then
  : "${APPLE_NOTARY_PASSWORD:?is required when APPLE_NOTARY_USER is set}"
fi

# --- Import the certificate into a temporary keychain ---
work=$(mktemp -d)
keychain="$work/signing.keychain-db"
keychain_password=$(uuidgen)
original_keychains=()
while IFS= read -r line; do
  original_keychains+=("$(echo "$line" | sed -e 's/^[[:space:]]*"//' -e 's/"$//')")
done < <(security list-keychains -d user)

cleanup() {
  security list-keychains -d user -s ${original_keychains[@]+"${original_keychains[@]}"} || true
  security delete-keychain "$keychain" || true
  rm -rf "$work"
}
trap cleanup EXIT

(umask 077 && printf '%s' "$APPLE_CERTIFICATE" | base64 --decode >"$work/certificate.p12")
security create-keychain -p "$keychain_password" "$keychain"
security set-keychain-settings -lut 21600 "$keychain"
security unlock-keychain -p "$keychain_password" "$keychain"
security import "$work/certificate.p12" -P "$APPLE_CERTIFICATE_PASSWORD" -f pkcs12 -k "$keychain" -T /usr/bin/codesign
security set-key-partition-list -S apple-tool:,apple: -s -k "$keychain_password" "$keychain" >/dev/null
security list-keychains -d user -s "$keychain" ${original_keychains[@]+"${original_keychains[@]}"}

# Only this certificate type is accepted for apps distributed outside the App Store.
identity=$(security find-identity -v -p codesigning "$keychain" |
  awk -v team="($APPLE_TEAM_ID)" '/"Developer ID Application:/ && index($0, team) && !found++ { print $2 }')
if [ -z "$identity" ]; then
  echo "::error::APPLE_CERTIFICATE has no valid 'Developer ID Application' identity for APPLE_TEAM_ID"
  security find-identity -p codesigning "$keychain"
  exit 1
fi

# --- Sign the app, then the DMG that contains it ---
codesign --force --timestamp --options runtime --entitlements "$entitlements" --sign "$identity" "$app"
codesign --verify --deep --strict --verbose=2 "$app"
create_dmg
codesign --force --timestamp --sign "$identity" "$dmg"

if [ -z "${APPLE_NOTARY_USER:-}" ]; then
  echo "::warning::APPLE_NOTARY_USER is not set, the DMG is signed but not notarized"
  report false
  exit 0
fi

# --- Notarize the DMG, which also covers the app inside ---
credentials=(--apple-id "$APPLE_NOTARY_USER" --password "$APPLE_NOTARY_PASSWORD" --team-id "$APPLE_TEAM_ID")
# The status is checked below, so a rejected submission still prints its log.
xcrun notarytool submit "$dmg" "${credentials[@]}" --wait 2>&1 | tee "$work/notary.txt" || true
if ! grep -Eq '^[[:space:]]*status: Accepted' "$work/notary.txt"; then
  submission=$(awk '$1 == "id:" { print $2; exit }' "$work/notary.txt")
  if [ -n "$submission" ]; then
    xcrun notarytool log "$submission" "${credentials[@]}" || true
  fi
  echo "::error::Apple did not accept the notarization, see the log above"
  exit 1
fi

# --- Attach the approval so it works offline, then check what users will see ---
xcrun stapler staple "$dmg"
xcrun stapler validate "$dmg"
spctl --assess --type open --context context:primary-signature --verbose=2 "$dmg"
spctl --assess --type execute --verbose=2 "$app"
report true
