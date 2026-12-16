import { useState } from 'react'
import { Check, Copy } from 'lucide-react'
import type { AdminNode } from '../types'
import { Modal } from './Modal'

interface Props {
  node: AdminNode | null
  onClose: () => void
}

export function DeployModal({ node, onClose }: Props) {
  const [deployTab, setDeployTab] = useState<'systemd' | 'manual' | 'yaml'>('systemd')
  const [copiedKey, setCopiedKey] = useState('')

  const origin = window.location.origin
  const host = window.location.hostname || '127.0.0.1'
  const isTLS = window.location.protocol === 'https:'
  const port = window.location.port
    ? Number(window.location.port)
    : isTLS
      ? 443
      : 80

  function copyText(key: string, text: string) {
    void navigator.clipboard.writeText(text)
    setCopiedKey(key)
    window.setTimeout(() => setCopiedKey(''), 1800)
  }

  function buildInstallCmd(n: AdminNode): string {
    return `curl -fsSL ${origin}/install-agent.sh | sudo bash -s -- --host ${host} --port ${port}${isTLS ? ' --tls' : ''} --id ${n.id} --token ${n.token}`
  }

  function buildUninstallCmd(): string {
    return `curl -fsSL ${origin}/install-agent.sh | sudo bash -s -- --uninstall`
  }

  function buildAgentCmd(n: AdminNode): string {
    return `./pharos-agent --host ${host} --port ${port}${isTLS ? ' --tls' : ''} --id ${n.id} --token ${n.token}`
  }

  function buildAgentYaml(n: AdminNode): string {
    return `server:
  host: ${host}
  port: ${port}
  tls: ${isTLS}

agent:
  id: "${n.id}"
  token: "${n.token}"

report:
  interval_sec: 2`
  }

  return (
    <Modal
      open={Boolean(node)}
      title={node ? `接入配置 · ${node.name}` : '接入配置'}
      subtitle="在目标 Linux 服务器运行命令即可安装并上线"
      maxWidth="xl"
      onClose={onClose}
    >
      {node && (
        <div className="space-y-4">
          <div className="inline-flex rounded-lg border border-zinc-200 bg-zinc-50 p-0.5">
            {(
              [
                { id: 'systemd', label: '一键安装 (systemd)' },
                { id: 'manual', label: '手动运行' },
                { id: 'yaml', label: 'config.yml' },
              ] as const
            ).map((t) => (
              <button
                key={t.id}
                type="button"
                onClick={() => setDeployTab(t.id)}
                className={`px-3 py-1 text-xs rounded-md transition-colors cursor-pointer ${
                  deployTab === t.id
                    ? 'bg-white text-zinc-900 font-medium shadow-xs'
                    : 'text-zinc-500 hover:text-zinc-900'
                }`}
              >
                {t.label}
              </button>
            ))}
          </div>

          {deployTab === 'systemd' && (
            <div className="space-y-4">
              <div className="space-y-1.5">
                <div className="flex items-center justify-between text-xs text-zinc-500">
                  <span>安装并注册开机自启（自动识别 amd64 / arm64）</span>
                  <button
                    type="button"
                    onClick={() => copyText('install', buildInstallCmd(node))}
                    className="inline-flex items-center gap-1 text-zinc-700 hover:text-zinc-900 cursor-pointer"
                  >
                    {copiedKey === 'install' ? (
                      <>
                        <Check className="w-3.5 h-3.5 text-emerald-600" /> 已复制
                      </>
                    ) : (
                      <>
                        <Copy className="w-3.5 h-3.5" /> 复制命令
                      </>
                    )}
                  </button>
                </div>
                <pre className="bg-zinc-50 border border-zinc-200 rounded-lg p-3 text-xs text-zinc-800 overflow-x-auto whitespace-pre-wrap break-all">
                  {buildInstallCmd(node)}
                </pre>
                <p className="text-[11px] text-zinc-400">
                  优先从当前主控下载轻量 pharos-agent，缺失时自动回退 GitHub Releases。
                </p>
              </div>

              <div className="space-y-1.5 pt-2 border-t border-zinc-100">
                <div className="flex items-center justify-between text-xs text-zinc-500">
                  <span>卸载命令</span>
                  <button
                    type="button"
                    onClick={() => copyText('uninstall', buildUninstallCmd())}
                    className="inline-flex items-center gap-1 text-zinc-700 hover:text-zinc-900 cursor-pointer"
                  >
                    {copiedKey === 'uninstall' ? (
                      <>
                        <Check className="w-3.5 h-3.5 text-emerald-600" /> 已复制
                      </>
                    ) : (
                      <>
                        <Copy className="w-3.5 h-3.5" /> 复制
                      </>
                    )}
                  </button>
                </div>
                <pre className="bg-zinc-50 border border-zinc-200 rounded-lg p-2.5 text-xs text-zinc-600 overflow-x-auto">
                  {buildUninstallCmd()}
                </pre>
              </div>
            </div>
          )}

          {deployTab === 'manual' && (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between text-xs text-zinc-500">
                <span>直接运行轻量二进制（或用 pharos agent 子命令）</span>
                <button
                  type="button"
                  onClick={() => copyText('cmd', buildAgentCmd(node))}
                  className="inline-flex items-center gap-1 text-zinc-700 hover:text-zinc-900 cursor-pointer"
                >
                  {copiedKey === 'cmd' ? (
                    <>
                      <Check className="w-3.5 h-3.5 text-emerald-600" /> 已复制
                    </>
                  ) : (
                    <>
                      <Copy className="w-3.5 h-3.5" /> 复制命令
                    </>
                  )}
                </button>
              </div>
              <pre className="bg-zinc-50 border border-zinc-200 rounded-lg p-3 text-xs text-zinc-800 overflow-x-auto whitespace-pre-wrap break-all">
                {buildAgentCmd(node)}
              </pre>
            </div>
          )}

          {deployTab === 'yaml' && (
            <div className="space-y-1.5">
              <div className="flex items-center justify-between text-xs text-zinc-500">
                <span>保存为 config.yml 放到 pharos-agent 同级目录后直接运行</span>
                <button
                  type="button"
                  onClick={() => copyText('yml', buildAgentYaml(node))}
                  className="inline-flex items-center gap-1 text-zinc-700 hover:text-zinc-900 cursor-pointer"
                >
                  {copiedKey === 'yml' ? (
                    <>
                      <Check className="w-3.5 h-3.5 text-emerald-600" /> 已复制
                    </>
                  ) : (
                    <>
                      <Copy className="w-3.5 h-3.5" /> 复制 YAML
                    </>
                  )}
                </button>
              </div>
              <pre className="bg-zinc-50 border border-zinc-200 rounded-lg p-3 text-xs text-zinc-800 overflow-x-auto">
                {buildAgentYaml(node)}
              </pre>
            </div>
          )}

          <div className="pt-1 flex justify-end">
            <button
              type="button"
              onClick={onClose}
              className="h-8 px-4 rounded-lg bg-zinc-900 text-white text-xs font-medium hover:bg-zinc-800 cursor-pointer"
            >
              完成
            </button>
          </div>
        </div>
      )}
    </Modal>
  )
}
