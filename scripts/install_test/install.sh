# Runs inside the test container, with the network on.
set -euo pipefail
export HOMEBREW_NO_AUTO_UPDATE=1 HOMEBREW_NO_ANALYTICS=1 HOMEBREW_NO_ENV_HINTS=1
brew tap-new --no-git griffinclark/tap >/dev/null
# The formula is the one to publish, apart from where it finds the archive.
sed "s#https://github.com/griffinclark/vbear/releases/download/v$VERSION/#file:///release/#" /release/vbear.rb \
  > "$(brew --repository griffinclark/tap)/Formula/vbear.rb"
if brew trust --help >/dev/null 2>&1; then brew trust --formula griffinclark/tap/vbear; fi
brew install griffinclark/tap/vbear
brew test griffinclark/tap/vbear
if [ "$AGENTS" = yes ]; then
  brew install --quiet node
  npm install --global --silent --no-fund --no-audit @anthropic-ai/claude-code @openai/codex
  claude --version
  codex --version
fi
