import { useState } from 'react'
import { Button, CodeBlock, Segmented, toast } from 'oink-ui'
import { useI18n } from '../i18n'
import type { AdminNode } from '../types'
import { resolveEndpoint } from '../utils/url'
import { Modal } from './Modal'

interface Props {
  node: AdminNode | null
  publicUrl?: string
  onClose: () => void
}

function shellQuoteArg(value: string): string {
  if (/^[A-Za-z0-9._:/-]+$/.test(value)) {
    return value
  }
  return `'${value.replace(/'/g, `'\\''`)}'`
}

function psQuoteArg(value: string): string {
  return `'${value.replace(/'/g, `''`)}'`
}

export function DeployModal({ node, publicUrl, onClose }: Props) {
  const { t } = useI18n()
  const [deployTab, setDeployTab] = useState<'systemd' | 'cross' | 'manual' | 'yaml'>('systemd')
  const { origin, host, port, isTLS, fromConfig } = resolveEndpoint(publicUrl)

  function buildInstallCmd(n: AdminNode): string {
    return `curl -fsSL ${shellQuoteArg(`${origin}/install-agent.sh`)} | sudo bash -s -- --host ${shellQuoteArg(host)} --port ${port}${isTLS ? ' --tls' : ''} --id ${shellQuoteArg(n.id)} --token ${shellQuoteArg(n.token)}`
  }

  function buildUninstallCmd(): string {
    return `curl -fsSL ${shellQuoteArg(`${origin}/install-agent.sh`)} | sudo bash -s -- --uninstall`
  }

  function buildMacCmd(n: AdminNode): string {
    return `ARCH=$(uname -m | sed 's/x86_64/amd64/;s/arm64/arm64/') && curl -fsSL ${shellQuoteArg(`${origin}/downloads/pharos-agent-darwin-`)}"$ARCH" -o pharos-agent && chmod +x pharos-agent && ./pharos-agent --host ${shellQuoteArg(host)} --port ${port}${isTLS ? ' --tls' : ''} --id ${shellQuoteArg(n.id)} --token ${shellQuoteArg(n.token)}`
  }

  function buildWindowsCmd(n: AdminNode): string {
    return `Invoke-WebRequest -Uri ${psQuoteArg(`${origin}/downloads/pharos-agent-windows-amd64.exe`)} -OutFile "pharos-agent.exe"; .\\pharos-agent.exe --host ${psQuoteArg(host)} --port ${port}${isTLS ? ' --tls' : ''} --id ${psQuoteArg(n.id)} --token ${psQuoteArg(n.token)}`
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
                onChange={(v) => setDeployTab(v)}
                options={[
                  { value: 'systemd', label: t('一键安装 (systemd)') },
                  { value: 'cross', label: 'macOS / Windows' },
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
                  {t('执行时会提示选择是否开启 Agent 自动更新（每 6 小时检查主控 / GitHub 新版本并热更新）；二进制优先从当前主控下载，缺失时回退 GitHub Releases。')}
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

          {deployTab === 'cross' && (
            <div className="space-y-4">
              <CodeBlock
                title={t('macOS（自动区分 Apple Silicon / Intel）')}
                language="bash"
                wrap
                code={buildMacCmd(node)}
                onCopy={() => toast.success(t('已复制 macOS 启动命令'))}
              />
              <CodeBlock
                title={t('Windows（PowerShell）')}
                language="powershell"
                wrap
                code={buildWindowsCmd(node)}
                onCopy={() => toast.success(t('已复制 Windows 启动命令'))}
              />
              <p className="text-[11px] ph-text-3 leading-relaxed">
                {t('需先将对应的跨平台 Agent 二进制放到主控 pharos-data/agents/ 目录（或从 GitHub Releases 下载）。')}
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
