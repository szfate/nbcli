# The Packages workflow updates the URLs and checksums: .github/update_packages.py
class Nbcli < Formula
  desc "Print labels on a NIIMBOT B2 Pro label printer"
  homepage "https://github.com/szfate/nbcli"
  version "0.1.4"
  license "MIT"

  depends_on :macos

  on_arm do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.4/nbcli-v0.1.4-macos-arm64.tar.gz"
    sha256 "22140ce931deec98d94a17cb161fb36b3d596e16865b6e09bce3ecf3b77d2c22"
  end
  on_intel do
    url "https://github.com/szfate/nbcli/releases/download/v0.1.4/nbcli-v0.1.4-macos-amd64.tar.gz"
    sha256 "2448c75cccbf3f5d3d86538dc10c9831b70fdb2d54f5abbf315b94e98b8f4652"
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
