# The Packages workflow updates the URLs and checksums: .github/update_packages.py
class Nbcli < Formula
  desc "Print labels on a NIIMBOT B2 Pro label printer"
  homepage "https://github.com/szfate/nbcli"
  version "0.1.7"
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.7/nbcli-v0.1.7-macos-arm64.tar.gz"
    sha256 "ce02f3fa308c2337af0dbcb161a00e023ec726730a90bb547e6e6f6b0bf4f753"
  end
  on_intel do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.7/nbcli-v0.1.7-macos-amd64.tar.gz"
    sha256 "ebb0d79356b3abdcf57d66e32cc2ec3cf33763179a0086f39f4c8d327906ef1d"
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
