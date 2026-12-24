# The Packages workflow updates the URLs and checksums: .github/update_packages.py
class Nbcli < Formula
  desc "Print labels on a NIIMBOT B2 Pro label printer"
  homepage "https://github.com/szfate/nbcli"
  version "0.1.3"
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.3/nbcli-v0.1.3-macos-arm64.tar.gz"
    sha256 "2a7bbbc9e03a38a459f065d307717c3124a20955cb0f4fcd6be256175c3e949c"
  end
  on_intel do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.3/nbcli-v0.1.3-macos-amd64.tar.gz"
    sha256 "38101ce70ea826662a89695ebc63392ed7a65d60448961db8db424baedacdd5f"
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
