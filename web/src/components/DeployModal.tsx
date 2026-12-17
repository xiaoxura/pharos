import { useEffect, useMemo, useState } from 'react'
import { Badge, Button, CodeBlock, Segmented, toast } from 'oink-ui'
import { api } from '../api'
import { useI18n } from '../i18n'
import type { AdminNode, HostedAgentInfo } from '../types'
import { resolveEndpoint } from '../utils/url'
import { Modal } from './Modal'

interface Props {
  node: AdminNode | null
  publicUrl?: string
  onClose: () => void
}

type DeployTab = 'systemd' | 'macos' | 'windows' | 'manual' | 'yaml'
type DownloadSource = 'auto' | 'controller' | 'github'

function shellQuoteArg(value: string): string {
  if (/^[A-Za-z0-9._:/-]+$/.test(value)) {
    return value
  }
  return `'${value.replace(/'/g, `'\\''`)}'`
}

function psQuoteArg(value: string): string {
  return `'${value.replace(/'/g, `''`)}'`
}

function archSuffix(name: string): string {
  return name
    .replace(/^pharos-agent-(linux|darwin|windows)-/, '')
    .replace(/\.exe$/, '')
}

export function DeployModal({ node, publicUrl, onClose }: Props) {
  const { t, tf } = useI18n()
  const [deployTab, setDeployTab] = useState<DeployTab>('systemd')
  const [downloadSource, setDownloadSource] = useState<DownloadSource>('auto')
  const [hostedAgents, setHostedAgents] = useState<HostedAgentInfo[]>([])
  const { origin, host, port, isTLS, fromConfig } = resolveEndpoint(publicUrl)
  const githubReleaseBase = 'https://github.com/xiaoxura/pharos/releases/latest/download'

  useEffect(() => {
    if (!node) return
    let cancelled = false
    api
      .adminUpdateInfo()
      .then((info) => {
        if (!cancelled) {
          setHostedAgents(info.hosted_agents ?? [])
        }
      })
      .catch(() => {
        if (!cancelled) {
          setHostedAgents([])
        }
      })
    return () => {
      cancelled = true
    }
  }, [node])

  const linuxHosted = useMemo(
    () => hostedAgents.filter((a) => a.name.startsWith('pharos-agent-linux-')),
    [hostedAgents],
  )
  const macHosted = useMemo(
    () => hostedAgents.filter((a) => a.name.startsWith('pharos-agent-darwin-')),
    [hostedAgents],
  )
  const winHosted = useMemo(
    () => hostedAgents.filter((a) => a.name.startsWith('pharos-agent-windows-')),
    [hostedAgents],
  )

  const hasLinuxHosted = linuxHosted.length > 0
  const hasMacHosted = macHosted.length > 0
  const hasWinHosted = winHosted.length > 0

  const sourceOptions = useMemo<{ value: DownloadSource; label: string }[]>(() => {
    if (deployTab === 'systemd') {
      const opts: { value: DownloadSource; label: string }[] = [{ value: 'auto', label: t('自动') }]
      if (hasLinuxHosted) {
        opts.push({ value: 'controller', label: t('仅主控') })
      }
      opts.push({ value: 'github', label: 'GitHub' })
      return opts
    }
    if (deployTab === 'macos') {
      return hasMacHosted
        ? [
            { value: 'controller', label: t('仅主控') },
            { value: 'github', label: 'GitHub' },
          ]
        : [{ value: 'github', label: 'GitHub' }]
    }
    if (deployTab === 'windows') {
      return hasWinHosted
        ? [
            { value: 'controller', label: t('仅主控') },
            { value: 'github', label: 'GitHub' },
          ]
        : [{ value: 'github', label: 'GitHub' }]
    }
    return []
  }, [deployTab, hasLinuxHosted, hasMacHosted, hasWinHosted, t])

  const effectiveSource: DownloadSource = useMemo(() => {
    if (sourceOptions.some((o) => o.value === downloadSource)) {
      return downloadSource
    }
    return sourceOptions[0]?.value ?? 'github'
  }, [sourceOptions, downloadSource])

  useEffect(() => {
    if (sourceOptions.length > 0 && !sourceOptions.some((o) => o.value === downloadSource)) {
      setDownloadSource(sourceOptions[0].value)
    }
  }, [sourceOptions, downloadSource])

  const activeHostedList =
    deployTab === 'systemd'
      ? linuxHosted
      : deployTab === 'macos'
        ? macHosted
        : deployTab === 'windows'
          ? winHosted
          : []

  function buildInstallCmd(n: AdminNode): string {
    const srcFlag = ` --source ${effectiveSource}`
    return `curl -fsSL ${shellQuoteArg(`${origin}/install-agent.sh`)} | sudo bash -s -- --host ${shellQuoteArg(host)} --port ${port}${isTLS ? ' --tls' : ''} --id ${shellQuoteArg(n.id)} --token ${shellQuoteArg(n.token)}${srcFlag}`
  }

  function buildUninstallCmd(): string {
    return `curl -fsSL ${shellQuoteArg(`${origin}/install-agent.sh`)} | sudo bash -s -- --uninstall`
  }

  function buildMacCmd(n: AdminNode): string {
    const base = effectiveSource === 'controller' && hasMacHosted ? `${origin}/downloads` : githubReleaseBase
    return `ARCH=$(uname -m | sed 's/x86_64/amd64/;s/arm64/arm64/') && curl -fsSL ${shellQuoteArg(`${base}/pharos-agent-darwin-`)}"$ARCH" -o pharos-agent && chmod +x pharos-agent && ./pharos-agent --host ${shellQuoteArg(host)} --port ${port}${isTLS ? ' --tls' : ''} --id ${shellQuoteArg(n.id)} --token ${shellQuoteArg(n.token)}`
  }

  function buildWindowsCmd(n: AdminNode): string {
    const base = effectiveSource === 'controller' && hasWinHosted ? `${origin}/downloads` : githubReleaseBase
    return `Invoke-WebRequest -Uri ${psQuoteArg(`${base}/pharos-agent-windows-amd64.exe`)} -OutFile "pharos-agent.exe"; .\\pharos-agent.exe --host ${psQuoteArg(host)} --port ${port}${isTLS ? ' --tls' : ''} --id ${psQuoteArg(n.id)} --token ${psQuoteArg(n.token)}`
  }

  function buildAgentCmd(n: AdminNode): string {
    return `./pharos-agent --host ${shellQuoteArg(host)} --port ${port}${isTLS ? ' --tls' : ''} --id ${shellQuoteArg(n.id)} --token ${shellQuoteArg(n.token)}`
  }

  function buildAgentYaml(n: AdminNode): string {
    return `server:
  host: ${JSON.stringify(host)}
  port: ${port}
  tls: ${isTLS}

agent:
  id: ${JSON.stringify(n.id)}
  token: ${JSON.stringify(n.token)}
  auto_update: false

report:
  interval_sec: 2`
  }

  const showSourceBar = deployTab === 'systemd' || deployTab === 'macos' || deployTab === 'windows'

  return (
    <Modal
      open={Boolean(node)}
      title={node ? `${t('接入配置')} · ${node.name}` : t('接入配置')}
      subtitle={t('在目标服务器上运行命令即可安装并上线（支持 Linux / macOS / Windows）')}
      maxWidth="xl"
      onClose={onClose}
    >
      {node && (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="overflow-x-auto max-w-full">
              <Segmented
                size="sm"
                value={deployTab}
                onChange={(v) => setDeployTab(v as DeployTab)}
                options={[
                  { value: 'systemd', label: 'Linux (systemd)' },
                  { value: 'macos', label: 'macOS' },
                  { value: 'windows', label: 'Windows' },
                  { value: 'manual', label: t('手动运行') },
                  { value: 'yaml', label: 'config.yml' },
                ]}
              />
            </div>
            <span className="text-[11px] ph-text-3">
              {t('主控')}：<code className="ph-text-2">{origin}</code>
              {fromConfig ? '' : ` (${t('当前地址')})`}
            </span>
          </div>

          {showSourceBar && (
            <div className="flex flex-wrap items-center justify-between gap-2 px-3 py-2 rounded-[var(--ok-r-2)] bg-[var(--ok-fill)]">
              <div className="flex flex-wrap items-center gap-2 min-w-0">
                <span className="text-xs ph-text-2">{t('二进制下载源')}</span>
                {activeHostedList.length > 0 ? (
                  <Badge tone="success" variant="soft">
                    {tf('主控已托管：{0}', activeHostedList.map((a) => archSuffix(a.name)).join(' / '))}
                  </Badge>
                ) : (
                  <Badge tone="neutral" variant="soft">
                    {t('主控未托管该平台文件')}
                  </Badge>
                )}
              </div>
              {sourceOptions.length > 1 ? (
                <Segmented
                  size="sm"
                  value={effectiveSource}
                  onChange={(v) => setDownloadSource(v as DownloadSource)}
                  options={sourceOptions}
                />
              ) : (
                <Badge tone="neutral">GitHub</Badge>
              )}
            </div>
          )}

          {deployTab === 'systemd' && (
            <div className="space-y-4">
              <div className="space-y-2">
                <CodeBlock
                  title={t('安装并注册开机自启（自动识别 amd64 / arm64）')}
                  language="bash"
                  wrap
                  code={buildInstallCmd(node)}
                  onCopy={() => toast.success(t('已复制一键安装命令'))}
                />
                <p className="text-[11px] ph-text-3 leading-relaxed">
                  {effectiveSource === 'controller'
                    ? t('仅从当前主控下载 Agent 二进制（适合国内节点，主控已托管对应架构文件）。')
                    : effectiveSource === 'github'
                      ? t('直接从 GitHub Releases 下载并校验 SHA-256（适合海外节点，不消耗主控带宽）。')
                      : t('优先从当前主控下载，缺失时自动回退 GitHub Releases；执行时会提示选择是否开启每 6 小时自动更新。')}
                </p>
              </div>

              <CodeBlock
                title={t('卸载命令')}
                language="bash"
                wrap
                code={buildUninstallCmd()}
                onCopy={() => toast.success(t('已复制卸载命令'))}
              />
            </div>
          )}

          {deployTab === 'macos' && (
            <div className="space-y-2">
              <CodeBlock
                title={t('macOS（自动区分 Apple Silicon / Intel）')}
                language="bash"
                wrap
                code={buildMacCmd(node)}
                onCopy={() => toast.success(t('已复制 macOS 启动命令'))}
              />
              <p className="text-[11px] ph-text-3 leading-relaxed">
                {effectiveSource === 'controller' && hasMacHosted
                  ? t('从当前主控 pharos-data/agents/ 直接下载 macOS Agent 二进制。')
                  : t('当前主控未托管 macOS 二进制，命令默认从 GitHub Releases 下载；如需走主控请在「系统设置 -> 存储维护」中拉取或上传。')}
              </p>
            </div>
          )}

          {deployTab === 'windows' && (
            <div className="space-y-2">
              <CodeBlock
                title={t('Windows（PowerShell）')}
                language="powershell"
                wrap
                code={buildWindowsCmd(node)}
                onCopy={() => toast.success(t('已复制 Windows 启动命令'))}
              />
              <p className="text-[11px] ph-text-3 leading-relaxed">
                {effectiveSource === 'controller' && hasWinHosted
                  ? t('从当前主控 pharos-data/agents/ 直接下载 Windows Agent 二进制。')
                  : t('当前主控未托管 Windows 二进制，命令默认从 GitHub Releases 下载；如需走主控请在「系统设置 -> 存储维护」中拉取或上传。')}
              </p>
            </div>
          )}

          {deployTab === 'manual' && (
            <CodeBlock
              title={t('直接运行轻量二进制（或使用 pharos agent 子命令）')}
              language="bash"
              wrap
              code={buildAgentCmd(node)}
              onCopy={() => toast.success(t('已复制启动命令'))}
            />
          )}

          {deployTab === 'yaml' && (
            <CodeBlock
              title={t('保存为 config.yml 放到 pharos-agent 同级目录')}
              language="yaml"
              code={buildAgentYaml(node)}
              onCopy={() => toast.success(t('已复制 config.yml'))}
            />
          )}

          <div className="pt-1 flex justify-end">
            <Button type="button" variant="primary" size="sm" onClick={onClose}>
              {t('完成')}
            </Button>
          </div>
        </div>
      )}
    </Modal>
  )
}
