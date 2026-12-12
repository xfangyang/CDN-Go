import type {
  cdnservicev1_IssueInstallTokenResponse,
  cdnservicev1_NodeInstallationBootstrap,
} from '@cdn/api/cdn/admin';

function shellQuote(value: string) {
  return `'${value.replaceAll("'", `'"'"'`)}'`;
}

// M3-10/U-038: fail closed on incomplete deployment facts, including old servers.
export function validNodeBootstrap(
  value?: cdnservicev1_NodeInstallationBootstrap,
): value is { [K in keyof cdnservicev1_NodeInstallationBootstrap]: string } {
  if (
    !value ||
    /[?#]/.test(value.masterUrl || '') ||
    ![
      value.caSha256,
      value.releasePublicKeySha256,
      value.installerSha256,
    ].every((digest) => /^[a-f\d]{64}$/.test(digest || ''))
  )
    return false;
  try {
    const url = new URL(value.masterUrl || '');
    return (
      url.protocol === 'https:' &&
      Boolean(url.hostname) &&
      !url.username &&
      !url.password &&
      !url.search &&
      !url.hash &&
      url.pathname === '/'
    );
  } catch {
    // Pure local validation of a public URL, no request/error payload to log.
    return false;
  }
}

export function nodeInstallExpired(
  value: cdnservicev1_IssueInstallTokenResponse | undefined,
  now: number,
) {
  const expires = Date.parse(value?.data?.expiresAt || '');
  return !Number.isFinite(expires) || now >= expires;
}

// The copyable command contains no token. Bash reads it silently from the TTY
// only after independently provisioned trust and the HTTPS script are verified.
export function nodeInstallCommand(
  value: cdnservicev1_IssueInstallTokenResponse | undefined,
  now: number,
) {
  if (
    !value?.installationReady ||
    value.reason ||
    !value.token ||
    nodeInstallExpired(value, now) ||
    !validNodeBootstrap(value.bootstrap)
  )
    return '';
  const bootstrap = value.bootstrap;
  const master = shellQuote(bootstrap.masterUrl);
  const body = [
    'set +x',
    'set -euo pipefail',
    'umask 077',
    'test "$(id -u)" = 0',
    'cdn_ca=/root/cdn-bootstrap/communication-ca.pem',
    'cdn_public=/root/cdn-bootstrap/release-public.pem',
    'cdn_ca_sha=$(openssl x509 -in "$cdn_ca" -outform DER | sha256sum | cut -d " " -f1)',
    `test "$cdn_ca_sha" = ${shellQuote(bootstrap.caSha256)}`,
    'cdn_public_sha=$(openssl pkey -pubin -in "$cdn_public" -outform DER | sha256sum | cut -d " " -f1)',
    `test "$cdn_public_sha" = ${shellQuote(bootstrap.releasePublicKeySha256)}`,
    'cdn_script=$(mktemp /root/cdn-bootstrap/.install.XXXXXXXX)',
    'trap \'unset CDN_AGENT_INSTALL_TOKEN; rm -f "$cdn_script"\' EXIT',
    `curl --fail --silent --show-error --proto '=https' --tlsv1.2 --cacert "$cdn_ca" --output "$cdn_script" ${shellQuote(`${bootstrap.masterUrl}/agent/install.sh`)}`,
    'cdn_script_sha=$(sha256sum "$cdn_script" | cut -d " " -f1)',
    `test "$cdn_script_sha" = ${shellQuote(bootstrap.installerSha256)}`,
    'IFS= read -r -p "Node main IPv4: " CDN_NODE_MAIN_IP </dev/tty',
    'IFS= read -r -s -p "Installation token: " CDN_AGENT_INSTALL_TOKEN </dev/tty',
    String.raw`printf "\n" >/dev/tty`,
    'export CDN_AGENT_INSTALL_TOKEN',
    `sh "$cdn_script" --master ${master} --ca-file "$cdn_ca" --ca-sha256 ${shellQuote(bootstrap.caSha256)} --release-public-key "$cdn_public" --main-ip "$CDN_NODE_MAIN_IP"`,
  ].join('\n');
  return `bash -c ${shellQuote(body)}`;
}

export function nodeInstallationReason(reason?: string) {
  switch (reason) {
    case 'INSTALLATION_COMMUNICATION_INVALID':
    case 'INSTALLATION_COMMUNICATION_UNCONFIGURED': {
      return 'nodes.installCommunicationMissing';
    }
    case 'INSTALLATION_RELEASE_KEY_INVALID':
    case 'INSTALLATION_TLS_REQUIRED':
    case 'INSTALLATION_TRUST_INVALID': {
      return 'nodes.installTrustInvalid';
    }
    case 'INSTALLATION_SIGNING_UNCONFIGURED': {
      return 'nodes.installSigningMissing';
    }
    case 'NODE_ARTIFACTS_UNCONFIGURED': {
      return 'nodes.artifactsUnconfigured';
    }
    case 'NODE_RELEASES_EMPTY': {
      return 'nodes.installNoReleases';
    }
    default: {
      return 'nodes.installationNotReady';
    }
  }
}
