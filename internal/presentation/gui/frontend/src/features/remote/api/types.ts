export type RemoteTransportMode = 'tailscale0' | 'tsnet' | 'lan' | 'cloudflare' | 'loopback_test';

export type RemoteProviderID = 'tailscale' | 'lan' | 'cloudflare' | 'loopback_test';

export interface RemoteConfigDTO {
  enabled: boolean;
  transport: RemoteTransportMode;
  port: number;
  hostname?: string;
  enable_https?: boolean;
  require_device_token: boolean;
  allowed_tailscale_users?: string[];
  lan_bind_ip?: string;
  cloudflare_mode?: 'quick' | 'named';
  cloudflare_hostname?: string;
}

export interface TailscaleInfoDTO {
  available: boolean;
  ipv4?: string;
  ipv6?: string;
  dns_name?: string;
  login_name?: string;
  backend_state?: string;
}

export interface LANInfoDTO {
  available: boolean;
  ipv4?: string;
  ipv6?: string;
  interface_name?: string;
  addresses?: string[];
}

export interface CloudflareInfoDTO {
  available: boolean;
  binary_path?: string;
  version?: string;
  tunnel_mode?: 'quick' | 'named';
  tunnel_url?: string;
  named_configured?: boolean;
  hostname?: string;
}

export interface ProviderAvailabilityDTO {
  id: RemoteProviderID;
  label: string;
  available: boolean;
  summary: string;
  detail?: string;
  install_hint?: string;
  supports_https: boolean;
  requires_internet: boolean;
  addresses?: string[];
}

export interface RemoteDeviceSessionDTO {
  id: string;
  label: string;
  token_preview?: string;
  tailscale_user?: string;
  remote_addr?: string;
  created_at: string;
  last_seen_at: string;
  revoked: boolean;
}

export interface MachineDescriptorDTO {
  machine_id: string;
  instance_id: string;
  name: string;
  endpoint?: string;
  transport?: RemoteTransportMode;
  online: boolean;
  self: boolean;
}

export interface RemoteStatusDTO {
  config: RemoteConfigDTO;
  active_provider?: RemoteProviderID;
  running: boolean;
  is_https?: boolean;
  listen_addr?: string;
  access_url?: string;
  https_url?: string;
  https_warning?: string;
  tailscale: TailscaleInfoDTO;
  lan?: LANInfoDTO;
  cloudflare?: CloudflareInfoDTO;
  providers?: ProviderAvailabilityDTO[];
  active_sessions: RemoteDeviceSessionDTO[];
  warning?: string;
  machines: MachineDescriptorDTO[];
}

export interface IssuedRemoteTokenDTO {
  session: RemoteDeviceSessionDTO;
  token: string;
  pairing_url?: string;
}

export interface UpdateRemoteConfigInput {
  enabled?: boolean;
  transport?: RemoteTransportMode;
  port?: number;
  hostname?: string;
  enable_https?: boolean;
  require_device_token?: boolean;
  allowed_tailscale_users?: string[];
  lan_bind_ip?: string;
  cloudflare_mode?: 'quick' | 'named';
  cloudflare_hostname?: string;
  cloudflare_tunnel_token?: string;
}
