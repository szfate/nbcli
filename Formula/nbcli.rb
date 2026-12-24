# The Packages workflow updates the URLs and checksums: .github/update_packages.py
class Nbcli < Formula
  desc "Print labels on a NIIMBOT B2 Pro label printer"
  homepage "https://github.com/szfate/nbcli"
  version "0.1.2"
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.2/nbcli-v0.1.2-macos-arm64.tar.gz"
    sha256 "4a4a8bf898d50673beacb2ef6525c84a7f67a812769b88aa13c2c084eff4ab9e"
  end
  on_intel do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.2/nbcli-v0.1.2-macos-amd64.tar.gz"
    sha256 "d8b7bdf2a24892b8390d1a66d1b3680257547a9238cb333a901cb93dd9096c31"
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
