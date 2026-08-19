{ lib
, buildGoModule
, fetchFromGitHub
}:

buildGoModule rec {
  pname = "gravity-operator";
  version = "0.1.0";

  src = fetchFromGitHub {
    owner = "Sifr-Dev";
    repo = "Gravity";
    rev = "v${version}";
    hash = "sha256-ULQ3UPxMSG9eB8XWklfXBJsAboMQO1aIbEIiYDA7qN4=";
  };

  vendorHash = "sha256-PKdhiO1gqGvXOGslrJcblaQsA5qjCCFT49gyeMPt1d8=";

  subPackages = [ "cmd/operator" ];

  ldflags = [
    "-s"
    "-w"
    "-X"
    "github.com/Sifr-Dev/Gravity/internal/operator.Version=v${version}"
  ];

  # buildGoModule installs the command as $out/bin/operator; the packaged
  # command is named after the project.
  postInstall = ''
    mv $out/bin/operator $out/bin/gravity-operator
  '';

  meta = with lib; {
    description = "SLO-gated progressive delivery operator for Kubernetes";
    homepage = "https://github.com/Sifr-Dev/Gravity";
    license = licenses.mit;
    mainProgram = "gravity-operator";
    platforms = platforms.linux;
  };
}
