import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  BookOpen,
  Calendar,
  Check,
  CheckCircle2,
  ClipboardCheck,
  Compass,
  FileText,
  FolderOpen,
  FolderPlus,
  GraduationCap,
  Loader2,
  RefreshCw,
  Sparkles,
  Upload,
  X,
} from 'lucide-react';
import { api } from '../api/client';
import type {
  ChatSession,
  CourseFolderResult,
  StudyMode,
  WorkspaceFileEntry,
} from '../types';

export interface StudySetupPanelProps {
  session: ChatSession | null;
  isScoped: boolean;
  isNovice: boolean;
  defaultWorkspace: string;
  workspaceRootName: string;
  activeSubMode: StudyMode;
  onChangeSubMode: (mode: StudyMode) => void | Promise<void>;
  onSelectOrCreateCourse: (
    courseName: string,
    folderResult: CourseFolderResult
  ) => Promise<ChatSession | null>;
  onSaveExamAndStartReview: (
    examDate: string,
    examScope: string,
    readiness: string
  ) => Promise<void>;
  onQuickSend: (prompt: string) => void;
  onOpenFilesDrawer: () => void;
  onExitStudy?: () => void;
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes < 1024) return `${bytes || 0} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

function addDaysISO(days: number): string {
  const d = new Date();
  d.setDate(d.getDate() + days);
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
}

export const StudySetupPanel: React.FC<StudySetupPanelProps> = ({
  session,
  isScoped,
  isNovice,
  defaultWorkspace,
  workspaceRootName,
  activeSubMode,
  onChangeSubMode,
  onSelectOrCreateCourse,
  onSaveExamAndStartReview,
  onQuickSend,
  onOpenFilesDrawer,
  onExitStudy,
}) => {
  const courseBound = Boolean(session && !session.no_workspace && session.study_course);
  const currentCourse = courseBound ? session?.study_course || '' : '';

  const [switchingCourse, setSwitchingCourse] = useState(false);
  const [courseName, setCourseName] = useState('');
  const [creatingCourse, setCreatingCourse] = useState(false);
  const [courseErr, setCourseErr] = useState('');
  const [existingFolders, setExistingFolders] = useState<string[]>([]);
  const [loadingFolders, setLoadingFolders] = useState(false);

  const [materials, setMaterials] = useState<WorkspaceFileEntry[]>([]);
  const [loadingMaterials, setLoadingMaterials] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [uploadErr, setUploadErr] = useState('');
  const [dragOver, setDragOver] = useState(false);
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const [examDate, setExamDate] = useState(session?.study_exam_date || '');
  const [examScope, setExamScope] = useState(session?.study_exam_scope || '');
  const [readiness, setReadiness] = useState('学过一遍容易忘');
  const [startingReview, setStartingReview] = useState(false);

  useEffect(() => {
    setExamDate(session?.study_exam_date || '');
    setExamScope(session?.study_exam_scope || '');
  }, [session?.id, session?.study_exam_date, session?.study_exam_scope]);

  // Load candidate existing course folders from Folder A (scoped) or default workspace (unscoped).
  useEffect(() => {
    let cancelled = false;
    setLoadingFolders(true);
    if (isScoped) {
      api
        .listWorkspaceFolders()
        .then((resp) => {
          if (cancelled) return;
          setExistingFolders(
            Array.isArray(resp.folders) ? resp.folders.map((f) => f.name) : []
          );
        })
        .catch(() => {
          if (!cancelled) setExistingFolders([]);
        })
        .finally(() => {
          if (!cancelled) setLoadingFolders(false);
        });
    } else {
      api
        .browseFS(defaultWorkspace, false)
        .then((resp) => {
          if (cancelled) return;
          setExistingFolders(
            Array.isArray(resp.entries) ? resp.entries.map((e) => e.name) : []
          );
        })
        .catch(() => {
          if (!cancelled) setExistingFolders([]);
        })
        .finally(() => {
          if (!cancelled) setLoadingFolders(false);
        });
    }
    return () => {
      cancelled = true;
    };
  }, [isScoped, defaultWorkspace]);

  const loadMaterials = useCallback(async (sid: string) => {
    setLoadingMaterials(true);
    try {
      const resp = await api.listSessionFiles(sid, '', false);
      setMaterials(Array.isArray(resp.entries) ? resp.entries : []);
    } catch {
      setMaterials([]);
    } finally {
      setLoadingMaterials(false);
    }
  }, []);

  useEffect(() => {
    if (courseBound && session?.id) {
      void loadMaterials(session.id);
    } else {
      setMaterials([]);
    }
  }, [courseBound, session?.id, loadMaterials]);

  const handleSubmitCourse = async (rawName: string) => {
    const trimmed = rawName.trim();
    if (!trimmed || creatingCourse) return;
    setCreatingCourse(true);
    setCourseErr('');
    try {
      const res = await api.createCourseFolder(
        trimmed,
        isScoped ? undefined : defaultWorkspace
      );
      const createdSess = await onSelectOrCreateCourse(res.course_name, res);
      setCourseName('');
      setSwitchingCourse(false);
      if (createdSess?.id) {
        void loadMaterials(createdSess.id);
      }
    } catch (err) {
      setCourseErr(err instanceof Error ? err.message : '创建课程文件夹失败，请重试');
    } finally {
      setCreatingCourse(false);
    }
  };

  const handleUploadTextbooks = async (fileList: FileList | File[]) => {
    if (!session?.id || uploading) return;
    const files = Array.from(fileList);
    if (files.length === 0) return;
    setUploading(true);
    setUploadErr('');
    try {
      for (const file of files) {
        await api.uploadSessionFile(session.id, file, '');
      }
      await loadMaterials(session.id);
    } catch (err) {
      setUploadErr(err instanceof Error ? err.message : '教材上传失败');
    } finally {
      setUploading(false);
    }
  };

  const fileItems = useMemo(
    () => materials.filter((m) => !m.is_dir),
    [materials]
  );

  const explorePrompts = useMemo(
    () => [
      {
        title: '梳理知识框架',
        text: `请先通读《${currentCourse || '本课程'}》文件夹里的电子教材，为我梳理整门课的知识框架与章节重点。`,
      },
      {
        title: '解释核心概念',
        text: `结合《${currentCourse || '本课程'}》教材内容，用通俗易懂的方式讲解最核心的几个概念。`,
      },
      {
        title: '典型例题精讲',
        text: `请根据《${currentCourse || '本课程'}》教材，出 2 道代表性例题并逐步带我理解解题思路。`,
      },
      {
        title: '重点公式与定义',
        text: `请帮我整理《${currentCourse || '本课程'}》教材中需要重点记忆的定义、公式或核心结论。`,
      },
    ],
    [currentCourse]
  );

  const handleStartReview = async (e: React.FormEvent) => {
    e.preventDefault();
    if (startingReview) return;
    setStartingReview(true);
    try {
      await onSaveExamAndStartReview(examDate.trim(), examScope.trim(), readiness);
    } finally {
      setStartingReview(false);
    }
  };

  return (
    <div className="mx-auto w-full max-w-2xl py-6 text-left sm:py-10">
      {/* Header */}
      <div className="mb-5 flex flex-wrap items-start justify-between gap-3">
        <div className="flex items-start gap-3">
          <div className="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl bg-emerald-50 text-emerald-600 ring-1 ring-emerald-200 dark:bg-emerald-500/15 dark:text-emerald-300 dark:ring-emerald-500/30">
            <GraduationCap className="h-6 w-6" />
          </div>
          <div>
            <h2 className="text-lg font-semibold text-slate-900 dark:text-white">
              学习模式
            </h2>
            <p className="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
              {isNovice
                ? '建课程文件夹 → 放入电子教材 → 选择自由探索或考前复习'
                : '按课程建立工作区目录并放入教材，支持自由探索问答与考前计划复习'}
            </p>
          </div>
        </div>
        {onExitStudy && (
          <button
            type="button"
            onClick={onExitStudy}
            className="rounded-lg border border-slate-200 bg-white px-2.5 py-1 text-xs text-slate-500 transition hover:border-slate-300 hover:text-slate-800 dark:border-slate-700 dark:bg-slate-900 dark:text-slate-400 dark:hover:text-slate-200"
          >
            返回普通对话
          </button>
        )}
      </div>

      <div className="space-y-3.5">
        {/* Step 1: Course folder */}
        <section
          className={`rounded-2xl border p-4 shadow-2xs transition ${
            courseBound && !switchingCourse
              ? 'border-emerald-200/90 bg-emerald-50/40 dark:border-emerald-500/30 dark:bg-emerald-950/20'
              : 'border-slate-200 bg-white dark:border-slate-800 dark:bg-slate-900/80'
          }`}
        >
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              {courseBound && !switchingCourse ? (
                <CheckCircle2 className="h-4.5 w-4.5 shrink-0 text-emerald-600 dark:text-emerald-400" />
              ) : (
                <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-600 text-[11px] font-semibold text-white">
                  1
                </span>
              )}
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                {courseBound && !switchingCourse
                  ? `已进入课程文件夹：《${currentCourse}》`
                  : '创建或选择课程文件夹'}
              </h3>
            </div>
            {courseBound && (
              <button
                type="button"
                onClick={() => setSwitchingCourse((v) => !v)}
                className="text-xs font-medium text-indigo-600 hover:underline dark:text-indigo-400"
              >
                {switchingCourse ? '取消切换' : '切换课程'}
              </button>
            )}
          </div>

          {(!courseBound || switchingCourse) && (
            <div className="mt-3 space-y-3">
              <p className="text-xs text-slate-500 dark:text-slate-400">
                在「{isScoped ? workspaceRootName || '我的工作区' : defaultWorkspace || '默认目录'}」下创建一个以课程名命名的文件夹，用于存放电子教材与笔记。
              </p>

              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  void handleSubmitCourse(courseName);
                }}
                className="flex flex-wrap items-center gap-2"
              >
                <input
                  type="text"
                  value={courseName}
                  onChange={(e) => {
                    setCourseName(e.target.value);
                    if (courseErr) setCourseErr('');
                  }}
                  placeholder="输入课程名称，例如：高等数学、数据结构、英语四级"
                  maxLength={80}
                  className="min-w-[200px] flex-1 rounded-xl border border-slate-300 bg-slate-50 px-3 py-2 text-xs text-slate-900 placeholder-slate-400 focus:border-emerald-500 focus:bg-white focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white"
                />
                <button
                  type="submit"
                  disabled={!courseName.trim() || creatingCourse}
                  className="flex shrink-0 items-center gap-1.5 rounded-xl bg-emerald-600 px-4 py-2 text-xs font-medium text-white shadow-xs transition hover:bg-emerald-500 disabled:opacity-40"
                >
                  {creatingCourse ? (
                    <Loader2 className="h-3.5 w-3.5 animate-spin" />
                  ) : (
                    <FolderPlus className="h-3.5 w-3.5" />
                  )}
                  <span>创建 / 进入</span>
                </button>
              </form>

              {courseErr && (
                <div className="text-xs text-rose-600 dark:text-rose-400">{courseErr}</div>
              )}

              {(loadingFolders || existingFolders.length > 0) && (
                <div className="space-y-1.5">
                  <div className="text-[11px] font-medium text-slate-400 dark:text-slate-500">
                    或直接进入已有课程文件夹：
                  </div>
                  {loadingFolders ? (
                    <div className="flex items-center gap-1.5 text-xs text-slate-400">
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                      <span>正在读取文件夹...</span>
                    </div>
                  ) : (
                    <div className="flex flex-wrap gap-1.5">
                      {existingFolders.slice(0, 18).map((name) => (
                        <button
                          key={name}
                          type="button"
                          disabled={creatingCourse}
                          onClick={() => void handleSubmitCourse(name)}
                          className="inline-flex items-center gap-1 rounded-full border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-700 transition hover:border-emerald-400 hover:bg-emerald-50 hover:text-emerald-700 disabled:opacity-40 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300 dark:hover:border-emerald-500/50 dark:hover:text-emerald-300"
                        >
                          <FolderOpen className="h-3 w-3 text-amber-500" />
                          <span>{name}</span>
                        </button>
                      ))}
                    </div>
                  )}
                </div>
              )}
            </div>
          )}
        </section>

        {/* Step 2: Upload textbooks */}
        {courseBound && session && (
          <section className="rounded-2xl border border-slate-200 bg-white p-4 shadow-2xs dark:border-slate-800 dark:bg-slate-900/80">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                {fileItems.length > 0 ? (
                  <CheckCircle2 className="h-4.5 w-4.5 shrink-0 text-emerald-600 dark:text-emerald-400" />
                ) : (
                  <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-600 text-[11px] font-semibold text-white">
                    2
                  </span>
                )}
                <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                  放入电子教材与讲义
                </h3>
                {fileItems.length > 0 && (
                  <span className="rounded-full bg-emerald-100 px-2 py-0.5 text-[10px] font-semibold text-emerald-700 tabular-nums dark:bg-emerald-500/20 dark:text-emerald-300">
                    已检测到 {fileItems.length} 份资料
                  </span>
                )}
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => void loadMaterials(session.id)}
                  title="刷新文件夹内容（如果你通过飞牛文件管理直接放入了教材）"
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2 py-1 text-[11px] text-slate-600 transition hover:bg-slate-100 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300"
                >
                  <RefreshCw className={`h-3 w-3 ${loadingMaterials ? 'animate-spin' : ''}`} />
                  <span>刷新</span>
                </button>
                <button
                  type="button"
                  onClick={onOpenFilesDrawer}
                  className="inline-flex items-center gap-1 rounded-lg border border-slate-200 bg-slate-50 px-2 py-1 text-[11px] text-slate-600 transition hover:border-amber-300 hover:text-amber-700 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300"
                >
                  <FolderOpen className="h-3 w-3 text-amber-500" />
                  <span>浏览文件</span>
                </button>
              </div>
            </div>

            <input
              ref={fileInputRef}
              type="file"
              multiple
              className="hidden"
              onChange={(e) => {
                if (e.target.files) void handleUploadTextbooks(e.target.files);
                e.target.value = '';
              }}
            />

            <div
              onDragOver={(e) => {
                e.preventDefault();
                setDragOver(true);
              }}
              onDragLeave={(e) => {
                if (!e.currentTarget.contains(e.relatedTarget as Node | null)) {
                  setDragOver(false);
                }
              }}
              onDrop={(e) => {
                e.preventDefault();
                setDragOver(false);
                if (e.dataTransfer?.files && e.dataTransfer.files.length > 0) {
                  void handleUploadTextbooks(e.dataTransfer.files);
                }
              }}
              onClick={() => fileInputRef.current?.click()}
              className={`mt-3 flex cursor-pointer flex-col items-center justify-center rounded-xl border-2 border-dashed px-4 py-4 text-center transition ${
                dragOver
                  ? 'border-emerald-500 bg-emerald-50 dark:bg-emerald-500/15'
                  : 'border-slate-200 bg-slate-50/70 hover:border-emerald-400 hover:bg-emerald-50/40 dark:border-slate-700 dark:bg-slate-950/60 dark:hover:border-emerald-500/50'
              }`}
            >
              {uploading ? (
                <div className="flex items-center gap-2 text-xs font-medium text-emerald-700 dark:text-emerald-300">
                  <Loader2 className="h-4 w-4 animate-spin" />
                  <span>正在上传电子教材到课程文件夹...</span>
                </div>
              ) : (
                <>
                  <Upload className="mb-1.5 h-5 w-5 text-emerald-500 dark:text-emerald-400" />
                  <div className="text-xs font-medium text-slate-700 dark:text-slate-200">
                    点击上传或拖拽电子教材到此处（支持 PDF / EPUB / DOCX / PPTX / TXT / MD / 图片，≤100MB）
                  </div>
                  <div className="mt-0.5 text-[11px] text-slate-400 dark:text-slate-500">
                    也可直接在飞牛文件管理中将教材放进「{currentCourse}」文件夹，再点击右上角刷新
                  </div>
                </>
              )}
            </div>

            {uploadErr && (
              <div className="mt-2 flex items-center gap-1.5 rounded-lg bg-rose-50 px-2.5 py-1.5 text-xs text-rose-600 dark:bg-rose-500/10 dark:text-rose-300">
                <X className="h-3.5 w-3.5 shrink-0" />
                <span>{uploadErr}</span>
              </div>
            )}

            {fileItems.length > 0 && (
              <div className="mt-2.5 flex flex-wrap gap-1.5">
                {fileItems.slice(0, 12).map((f) => (
                  <span
                    key={f.rel_path}
                    className="inline-flex max-w-full items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-2 py-1 text-[11px] text-slate-700 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300"
                  >
                    <FileText className="h-3 w-3 shrink-0 text-emerald-500" />
                    <span className="max-w-[200px] truncate">{f.name}</span>
                    <span className="shrink-0 text-[10px] text-slate-400 tabular-nums">
                      {formatBytes(f.size)}
                    </span>
                  </span>
                ))}
                {fileItems.length > 12 && (
                  <button
                    type="button"
                    onClick={onOpenFilesDrawer}
                    className="rounded-lg px-2 py-1 text-[11px] text-indigo-600 hover:underline dark:text-indigo-400"
                  >
                    查看全部 {fileItems.length} 个文件
                  </button>
                )}
              </div>
            )}
          </section>
        )}

        {/* Step 3: Explore / Review mode cards */}
        {courseBound && session && (
          <section className="rounded-2xl border border-slate-200 bg-white p-4 shadow-2xs dark:border-slate-800 dark:bg-slate-900/80">
            <div className="mb-3 flex items-center gap-2">
              <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-600 text-[11px] font-semibold text-white">
                3
              </span>
              <h3 className="text-sm font-semibold text-slate-900 dark:text-white">
                选择学习模式
              </h3>
            </div>

            <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
              <button
                type="button"
                onClick={() => void onChangeSubMode('explore')}
                className={`flex items-start gap-3 rounded-xl border p-3 text-left transition ${
                  activeSubMode === 'explore'
                    ? 'border-emerald-400 bg-emerald-50/75 text-emerald-950 shadow-2xs ring-1 ring-emerald-300/60 dark:border-emerald-500/60 dark:bg-emerald-500/15 dark:text-emerald-100'
                    : 'border-slate-200 bg-slate-50/50 text-slate-700 hover:border-emerald-300 dark:border-slate-800 dark:bg-slate-950/60 dark:text-slate-300'
                }`}
              >
                <span
                  className={`mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-xl ${
                    activeSubMode === 'explore'
                      ? 'bg-emerald-600 text-white'
                      : 'bg-emerald-50 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-400'
                  }`}
                >
                  <Compass className="h-4 w-4" />
                </span>
                <div className="min-w-0">
                  <div className="text-xs font-semibold">自由探索模式</div>
                  <div className="mt-0.5 text-[11px] leading-snug text-slate-500 dark:text-slate-400">
                    结合教材自由提问，拆解概念、例题与知识框架
                  </div>
                </div>
              </button>

              <button
                type="button"
                onClick={() => void onChangeSubMode('review')}
                className={`flex items-start gap-3 rounded-xl border p-3 text-left transition ${
                  activeSubMode === 'review'
                    ? 'border-amber-400 bg-amber-50/75 text-amber-950 shadow-2xs ring-1 ring-amber-300/60 dark:border-amber-500/60 dark:bg-amber-500/15 dark:text-amber-100'
                    : 'border-slate-200 bg-slate-50/50 text-slate-700 hover:border-amber-300 dark:border-slate-800 dark:bg-slate-950/60 dark:text-slate-300'
                }`}
              >
                <span
                  className={`mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-xl ${
                    activeSubMode === 'review'
                      ? 'bg-amber-500 text-white'
                      : 'bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400'
                  }`}
                >
                  <ClipboardCheck className="h-4 w-4" />
                </span>
                <div className="min-w-0">
                  <div className="text-xs font-semibold">考试复习模式</div>
                  <div className="mt-0.5 text-[11px] leading-snug text-slate-500 dark:text-slate-400">
                    制定复习计划，逐题问答检验并给出直接客观反馈
                  </div>
                </div>
              </button>
            </div>

            {activeSubMode === 'explore' ? (
              <div className="mt-3.5 space-y-2">
                <div className="flex items-center gap-1.5 text-[11px] font-medium text-slate-500 dark:text-slate-400">
                  <BookOpen className="h-3.5 w-3.5 text-emerald-500" />
                  <span>直接点击开始探索，或在下方输入框自由提问：</span>
                </div>
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  {explorePrompts.map((p) => (
                    <button
                      key={p.title}
                      type="button"
                      onClick={() => onQuickSend(p.text)}
                      className="rounded-xl border border-slate-200 bg-white px-3 py-2.5 text-left transition hover:border-emerald-400 hover:bg-emerald-50/40 dark:border-slate-800 dark:bg-slate-950/70 dark:hover:border-emerald-500/40"
                    >
                      <div className="flex items-center gap-1.5 text-xs font-semibold text-slate-800 dark:text-slate-100">
                        <Sparkles className="h-3 w-3 text-emerald-500" />
                        <span>{p.title}</span>
                      </div>
                      <div className="mt-0.5 line-clamp-2 text-[11px] text-slate-500 dark:text-slate-400">
                        {p.text}
                      </div>
                    </button>
                  ))}
                </div>
              </div>
            ) : (
              <form
                onSubmit={handleStartReview}
                className="mt-3.5 space-y-3 rounded-xl border border-amber-200/80 bg-amber-50/40 p-3.5 dark:border-amber-500/25 dark:bg-amber-950/20"
              >
                <div className="space-y-1.5">
                  <label className="flex items-center gap-1.5 text-xs font-medium text-slate-800 dark:text-slate-100">
                    <Calendar className="h-3.5 w-3.5 text-amber-600 dark:text-amber-400" />
                    <span>考试时间</span>
                  </label>
                  <div className="flex flex-wrap items-center gap-2">
                    <input
                      type="date"
                      value={examDate}
                      onChange={(e) => setExamDate(e.target.value)}
                      className="rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs text-slate-900 focus:border-amber-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white"
                    />
                    {[
                      { label: '3 天后', days: 3 },
                      { label: '1 周后', days: 7 },
                      { label: '2 周后', days: 14 },
                      { label: '1 个月后', days: 30 },
                    ].map((opt) => {
                      const val = addDaysISO(opt.days);
                      return (
                        <button
                          key={opt.label}
                          type="button"
                          onClick={() => setExamDate(val)}
                          className={`rounded-full border px-2.5 py-1 text-[11px] transition ${
                            examDate === val
                              ? 'border-amber-500 bg-amber-500 font-medium text-white'
                              : 'border-slate-200 bg-white text-slate-600 hover:border-amber-300 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300'
                          }`}
                        >
                          {opt.label}
                        </button>
                      );
                    })}
                  </div>
                </div>

                <div className="space-y-1.5">
                  <div className="flex items-center justify-between gap-2">
                    <label className="text-xs font-medium text-slate-800 dark:text-slate-100">
                      考试范围
                    </label>
                    <button
                      type="button"
                      onClick={() => setExamScope('教材全部章节')}
                      className="text-[11px] font-medium text-amber-700 hover:underline dark:text-amber-300"
                    >
                      填入「教材全部章节」
                    </button>
                  </div>
                  <textarea
                    rows={2}
                    value={examScope}
                    onChange={(e) => setExamScope(e.target.value)}
                    placeholder="例如：第 1 章到第 5 章，重点考察极限计算与微分中值定理"
                    className="w-full resize-none rounded-lg border border-slate-300 bg-white px-3 py-2 text-xs text-slate-900 placeholder-slate-400 focus:border-amber-500 focus:outline-none dark:border-slate-700 dark:bg-slate-950 dark:text-white"
                  />
                </div>

                <div className="space-y-1.5">
                  <div className="text-xs font-medium text-slate-800 dark:text-slate-100">
                    当前掌握情况（可选）
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {['基础较薄弱', '学过一遍容易忘', '冲刺查漏补缺'].map((opt) => (
                      <button
                        key={opt}
                        type="button"
                        onClick={() => setReadiness(opt)}
                        className={`inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-[11px] transition ${
                          readiness === opt
                            ? 'border-amber-500 bg-amber-100 font-medium text-amber-900 dark:bg-amber-500/25 dark:text-amber-200'
                            : 'border-slate-200 bg-white text-slate-600 hover:border-amber-300 dark:border-slate-700 dark:bg-slate-950 dark:text-slate-300'
                        }`}
                      >
                        {readiness === opt && <Check className="h-3 w-3" />}
                        <span>{opt}</span>
                      </button>
                    ))}
                  </div>
                </div>

                <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                  <span className="text-[11px] text-slate-500 dark:text-slate-400">
                    反馈风格：对了直接确认，错了直接指出问题与教材依据，不硬夸，语气平和客观。
                  </span>
                  <button
                    type="submit"
                    disabled={startingReview}
                    className="inline-flex shrink-0 items-center gap-1.5 rounded-xl bg-amber-600 px-4 py-2 text-xs font-medium text-white shadow-xs transition hover:bg-amber-500 disabled:opacity-50"
                  >
                    {startingReview ? (
                      <Loader2 className="h-3.5 w-3.5 animate-spin" />
                    ) : (
                      <ClipboardCheck className="h-3.5 w-3.5" />
                    )}
                    <span>生成复习计划并开始问答复习</span>
                  </button>
                </div>
              </form>
            )}
          </section>
        )}
      </div>
    </div>
  );
};
