import React, { useContext, useEffect, useMemo, useState } from 'react';
import {
  Button,
  Card,
  Form,
  Grid,
  Header,
  Segment,
  Table,
} from 'semantic-ui-react';
import {
  API,
  copy,
  showError,
  showNotice,
  showSuccess,
  timestamp2string,
} from '../../helpers';
import { StatusContext } from '../../context/Status';
import { marked } from 'marked';
import { MODEL_API_CAPABILITIES } from '../../constants/modelApiCapabilities';

// Hide model price column until pricing display is reviewed (next release).
const SHOW_MODEL_PRICES = false;

const modeLabel = (row) => {
  if (row.kind !== 'llm') return '专用 API';
  if (row.chat && row.responses) return 'Chat + Responses';
  if (row.chat) return '仅 Chat';
  if (row.responses) return '仅 Responses';
  return '不可用';
};

const needsMaxCompletionTokens = (model) =>
  /^gpt-5/i.test(model) || /^o[1-9]/i.test(model);

/** Public API origin for copy-paste samples (must work with a real user key). */
const resolveApiOrigin = (serverAddress) => {
  const pageOrigin =
    typeof window !== 'undefined' ? window.location.origin : '';
  const cleanedServer = (serverAddress || '')
    .trim()
    .replace(/\/$/, '')
    .replace(/\/v1$/i, '');
  const isLoopback = (url) =>
    /^https?:\/\/(localhost|127\.0\.0\.1)(:\d+)?$/i.test(url || '');

  // On the real site, same-origin is correct.
  if (pageOrigin && !isLoopback(pageOrigin)) {
    return pageOrigin;
  }
  // Local frontend preview: prefer configured public server_address.
  if (cleanedServer && !isLoopback(cleanedServer)) {
    return cleanedServer;
  }
  return 'https://aiproxy.lmzgc.cn:8080';
};

const clientPreamble = (baseUrl) => `from openai import OpenAI

client = OpenAI(
    api_key="<YOUR_API_KEY>",
    base_url="${baseUrl}/v1",
)`;

/** @returns {{ title: string, code: string } | null} */
const sampleForApi = (baseUrl, row, api) => {
  if (!row) return null;
  const model = row.model;
  const client = clientPreamble(baseUrl);

  if (api === 'special') {
    if (row.kind === 'embedding') {
      return {
        title: 'Embeddings（/v1/embeddings）',
        code: `${client}

resp = client.embeddings.create(
    model="${model}",
    input="Say this is a test",
)
print(resp.data[0].embedding[:8])`,
      };
    }
    if (row.kind === 'audio_tts') {
      return {
        title: 'TTS（/v1/audio/speech）',
        code: `${client}

with client.audio.speech.with_streaming_response.create(
    model="${model}",
    voice="alloy",
    input="Say this is a test",
) as resp:
    resp.stream_to_file("speech.mp3")`,
      };
    }
    if (row.kind === 'audio_stt') {
      return {
        title: 'Transcriptions（/v1/audio/transcriptions）',
        code: `${client}

with open("speech.mp3", "rb") as f:
    resp = client.audio.transcriptions.create(
        model="${model}",
        file=f,
    )
print(resp.text)`,
      };
    }
    return null;
  }

  if (api === 'chat' && row.chat) {
    const maxArg = needsMaxCompletionTokens(model)
      ? '    max_completion_tokens=64,'
      : '    max_tokens=64,';
    const hint = needsMaxCompletionTokens(model)
      ? '\n# 注意：请用 max_completion_tokens，不要用 max_tokens'
      : '';
    return {
      title: 'Chat Completions（/v1/chat/completions）',
      code: `${client}
${hint}
resp = client.chat.completions.create(
    model="${model}",
    messages=[{"role": "user", "content": "Say this is a test"}],
${maxArg}
)
print(resp.choices[0].message.content)`,
    };
  }

  if (api === 'responses' && row.responses) {
    return {
      title: 'Responses（/v1/responses）',
      code: `${client}

resp = client.responses.create(
    model="${model}",
    input="Say this is a test",
    max_output_tokens=64,
)
print(resp.output_text)`,
    };
  }

  return null;
};

const CopyCheckButton = ({ title = '点击复制示例代码', onCopy }) => (
  <Button
    compact
    size='mini'
    color='green'
    title={title}
    content='✓'
    onClick={(e) => {
      e.stopPropagation();
      onCopy();
    }}
  />
);

const Home = () => {
  const [statusState] = useContext(StatusContext);
  const [homePageContentLoaded, setHomePageContentLoaded] = useState(false);
  const [homePageContent, setHomePageContent] = useState('');
  const [modelFilter, setModelFilter] = useState('');
  const [selectedModel, setSelectedModel] = useState(
    () => MODEL_API_CAPABILITIES[0]?.model || 'gpt-5.5'
  );

  const displayNotice = async () => {
    const res = await API.get('/api/notice');
    if (!res || !res.data) return;
    const { success, message, data } = res.data;
    if (success) {
      let oldNotice = localStorage.getItem('notice');
      if (data !== oldNotice && data !== '') {
        const htmlNotice = marked(data);
        showNotice(htmlNotice, true);
        localStorage.setItem('notice', data);
      }
    } else {
      showError(message);
    }
  };

  const displayHomePageContent = async () => {
    setHomePageContent(localStorage.getItem('home_page_content') || '');
    const res = await API.get('/api/home_page_content');
    if (!res || !res.data) {
      setHomePageContentLoaded(true);
      return;
    }
    const { success, message, data } = res.data;
    if (success) {
      let content = data;
      if (!data.startsWith('https://')) {
        content = marked.parse(data);
      }
      setHomePageContent(content);
      localStorage.setItem('home_page_content', content);
    } else {
      showError(message);
      setHomePageContent('加载首页内容失败...');
    }
    setHomePageContentLoaded(true);
  };

  const getStartTimeString = () => {
    const timestamp = statusState?.status?.start_time;
    return timestamp2string(timestamp);
  };

  const baseUrl = resolveApiOrigin(statusState?.status?.server_address);

  const filteredRows = useMemo(() => {
    const q = modelFilter.trim().toLowerCase();
    if (!q) return MODEL_API_CAPABILITIES;
    return MODEL_API_CAPABILITIES.filter((r) =>
      r.model.toLowerCase().includes(q)
    );
  }, [modelFilter]);

  const selectedRow = useMemo(() => {
    const exact = filteredRows.find((r) => r.model === selectedModel);
    if (exact) return exact;
    if (filteredRows.length === 1) return filteredRows[0];
    return (
      MODEL_API_CAPABILITIES.find((r) => r.model === selectedModel) ||
      filteredRows[0] ||
      null
    );
  }, [filteredRows, selectedModel]);

  const copyApiSample = async (row, api) => {
    setSelectedModel(row.model);
    const sample = sampleForApi(baseUrl, row, api);
    if (!sample) {
      showError('该模型不支持此接口');
      return;
    }
    const ok = await copy(sample.code);
    if (ok) {
      showSuccess(`已复制 ${row.model} · ${sample.title}`);
    } else {
      showError('复制失败，请检查浏览器剪贴板权限');
    }
  };

  useEffect(() => {
    displayNotice().then();
    displayHomePageContent().then();
  }, []);

  useEffect(() => {
    if (filteredRows.length === 1) {
      setSelectedModel(filteredRows[0].model);
    }
  }, [filteredRows]);

  return (
    <>
      {homePageContentLoaded && homePageContent === '' ? (
        <>
          <Segment>
            <Header as='h3'>模型一览</Header>

            <Form style={{ marginBottom: '0.75em' }}>
              <Form.Input
                icon='search'
                iconPosition='left'
                placeholder='过滤模型 ID（实时，如 gpt-5.5 / DeepSeek）'
                value={modelFilter}
                onChange={(e) => setModelFilter(e.target.value)}
                autoComplete='off'
              />
            </Form>

            <p style={{ marginBottom: '0.5em', color: '#888', fontSize: '0.9em' }}>
              显示 {filteredRows.length} / {MODEL_API_CAPABILITIES.length} 个模型
              {selectedRow ? (
                <>
                  {' '}
                  · 当前选中 <code>{selectedRow.model}</code>（{modeLabel(selectedRow)}）
                </>
              ) : null}
            </p>

            <div style={{ maxHeight: 360, overflowY: 'auto', marginBottom: '1em' }}>
              <Table celled selectable compact size='small'>
                <Table.Header>
                  <Table.Row>
                    <Table.HeaderCell>模型 ID</Table.HeaderCell>
                    <Table.HeaderCell width={2} textAlign='center'>
                      Chat
                    </Table.HeaderCell>
                    <Table.HeaderCell width={2} textAlign='center'>
                      Responses
                    </Table.HeaderCell>
                    {SHOW_MODEL_PRICES ? (
                      <Table.HeaderCell width={5} textAlign='center'>
                        价格（$/1M tokens
                        <br />
                        输入 / 输出）
                      </Table.HeaderCell>
                    ) : null}
                  </Table.Row>
                </Table.Header>
                <Table.Body>
                  {filteredRows.length === 0 ? (
                    <Table.Row>
                      <Table.Cell
                        colSpan={SHOW_MODEL_PRICES ? 4 : 3}
                        textAlign='center'
                        disabled
                      >
                        无匹配模型
                      </Table.Cell>
                    </Table.Row>
                  ) : (
                    filteredRows.map((row) => {
                      const active = selectedRow && selectedRow.model === row.model;
                      const special = sampleForApi(baseUrl, row, 'special');
                      return (
                        <Table.Row
                          key={row.model}
                          active={active}
                          style={{ cursor: 'pointer' }}
                          onClick={() => setSelectedModel(row.model)}
                        >
                          <Table.Cell>
                            <Button
                              basic
                              compact
                              size='mini'
                              title='点击复制模型 ID'
                              onClick={async (e) => {
                                e.stopPropagation();
                                setSelectedModel(row.model);
                                const ok = await copy(row.model);
                                if (ok) {
                                  showSuccess(`已复制模型 ID：${row.model}`);
                                } else {
                                  showError('复制失败');
                                }
                              }}
                              style={{
                                fontFamily: 'monospace',
                                maxWidth: '100%',
                                whiteSpace: 'normal',
                                textAlign: 'left',
                              }}
                              content={row.model}
                            />
                          </Table.Cell>
                          <Table.Cell textAlign='center'>
                            {row.chat ? (
                              <CopyCheckButton
                                onCopy={() => copyApiSample(row, 'chat')}
                              />
                            ) : special ? (
                              <CopyCheckButton
                                onCopy={() => copyApiSample(row, 'special')}
                              />
                            ) : (
                              '—'
                            )}
                          </Table.Cell>
                          <Table.Cell textAlign='center'>
                            {row.responses ? (
                              <CopyCheckButton
                                onCopy={() => copyApiSample(row, 'responses')}
                              />
                            ) : (
                              '—'
                            )}
                          </Table.Cell>
                          {SHOW_MODEL_PRICES ? (
                            <Table.Cell
                              textAlign='center'
                              title={row.priceTitle || ''}
                              style={{
                                fontVariantNumeric: 'tabular-nums',
                                whiteSpace: 'nowrap',
                              }}
                            >
                              {row.price || '—'}
                            </Table.Cell>
                          ) : null}
                        </Table.Row>
                      );
                    })
                  )}
                </Table.Body>
              </Table>
            </div>
          </Segment>
          <Segment>
            <Header as='h3'>系统状况</Header>
            <Grid columns={2} stackable>
              <Grid.Column>
                <Card fluid>
                  <Card.Content>
                    <Card.Header>系统信息</Card.Header>
                    <Card.Meta>系统信息总览</Card.Meta>
                    <Card.Description>
                      <p>名称：{statusState?.status?.system_name}</p>
                      <p>
                        版本：
                        {statusState?.status?.version
                          ? statusState?.status?.version
                          : 'unknown'}
                      </p>
                      <p>
                        源码：
                        <a
                          href='https://github.com/tjumyk/one-api'
                          target='_blank'
                          rel='noreferrer'
                        >
                          https://github.com/tjumyk/one-api
                        </a>
                      </p>
                      <p>启动时间：{getStartTimeString()}</p>
                    </Card.Description>
                  </Card.Content>
                </Card>
              </Grid.Column>
              <Grid.Column>
                <Card fluid>
                  <Card.Content>
                    <Card.Header>系统配置</Card.Header>
                    <Card.Meta>系统配置总览</Card.Meta>
                    <Card.Description>
                      <p>
                        邮箱验证：
                        {statusState?.status?.email_verification === true
                          ? '已启用'
                          : '未启用'}
                      </p>
                      <p>
                        LMZGC 身份验证：
                        {statusState?.status?.github_oauth === true
                          ? '已启用'
                          : '未启用'}
                      </p>
                      <p>
                        微信身份验证：
                        {statusState?.status?.wechat_login === true
                          ? '已启用'
                          : '未启用'}
                      </p>
                      <p>
                        Turnstile 用户校验：
                        {statusState?.status?.turnstile_check === true
                          ? '已启用'
                          : '未启用'}
                      </p>
                    </Card.Description>
                  </Card.Content>
                </Card>
              </Grid.Column>
            </Grid>
          </Segment>
        </>
      ) : (
        <>
          {homePageContent.startsWith('https://') ? (
            <iframe
              title='home-page-content'
              src={homePageContent}
              style={{ width: '100%', height: '100vh', border: 'none' }}
            />
          ) : (
            <div
              style={{ fontSize: 'larger' }}
              dangerouslySetInnerHTML={{ __html: homePageContent }}
            ></div>
          )}
        </>
      )}
    </>
  );
};

export default Home;
