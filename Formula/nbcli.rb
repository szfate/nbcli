# The Packages workflow updates the URLs and checksums: .github/update_packages.py
class Nbcli < Formula
  desc "Print labels on a NIIMBOT B2 Pro label printer"
  homepage "https://github.com/szfate/nbcli"
  version "0.1.6"
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.6/nbcli-v0.1.6-macos-arm64.tar.gz"
    sha256 "9ca6c24d0ba91d34f42bea63e1fff18bbedcedf005a310d0a78e88456a89cc30"
  end
  on_intel do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.6/nbcli-v0.1.6-macos-amd64.tar.gz"
    sha256 "77773aa38d341fa557857067195029dd1b826965166259ec4f18d4157522264c"
  end

  def install
    bin.install "nbcli"
    prefix.install "THIRD_PARTY_NOTICES.txt"
    pkgshare.install "skills"
  end

  test do
    assert_match "nbcli prints labels", shell_output("#{bin}/nbcli help")
  end
end
