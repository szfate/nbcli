# The Packages workflow updates the URLs and checksums: .github/update_packages.py
class Nbcli < Formula
  desc "Print labels on a NIIMBOT B2 Pro label printer"
  homepage "https://github.com/szfate/nbcli"
  version "0.1.5"
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.5/nbcli-v0.1.5-macos-arm64.tar.gz"
    sha256 "5a3a5a4198d754f5c0f54a90f99e1dc5ee76f9869481fa04e9da9a5ec3dc38dc"
  end
  on_intel do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.5/nbcli-v0.1.5-macos-amd64.tar.gz"
    sha256 "a84a8d945bb17fdf68f56a2cac13f7b158e996e70331cc55e33b99cb1019b50e"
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
