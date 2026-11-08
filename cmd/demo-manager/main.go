package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/hx-w/minidemo-encoder/internal/demomanager"
	"github.com/hx-w/minidemo-encoder/internal/parser"
)

type console struct {
	in         *bufio.Scanner
	out        io.Writer
	cfg        *demomanager.Config
	configPath string
	closed     bool
}

func (m *console) ask(prompt string) string {
	fmt.Fprint(m.out, prompt)
	if !m.in.Scan() {
		m.closed = true
		return "0"
	}
	return strings.TrimSpace(m.in.Text())
}

func (m *console) confirm(question string) bool {
	answer := strings.ToLower(m.ask(question + " [y/N]: "))
	return answer == "y" || answer == "yes"
}

func (m *console) save() {
	if err := m.cfg.Save(m.configPath); err != nil {
		fmt.Fprintf(m.out, "保存设置失败: %v\n", err)
	}
}

func (m *console) folderDialog(initial string) (string, error) {
	if runtime.GOOS != "windows" {
		return "", fmt.Errorf("graphical folder picker is only available on Windows; paste a folder path instead")
	}
	// InitialDirectory is escaped as a PowerShell single-quoted literal.
	initial = strings.ReplaceAll(initial, "'", "''")
	script := "Add-Type -AssemblyName System.Windows.Forms; " +
		"$d = New-Object System.Windows.Forms.FolderBrowserDialog; " +
		"$d.Description = 'Select the folder containing CS:GO or Demo files'; " +
		"$d.SelectedPath = '" + initial + "'; " +
		"if ($d.ShowDialog() -eq [System.Windows.Forms.DialogResult]::OK) { [Console]::Out.Write($d.SelectedPath) }"
	out, err := exec.Command("powershell.exe", "-NoProfile", "-STA", "-Command", script).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func (m *console) chooseFolder(label string, initial string) string {
	fmt.Fprintf(m.out, "\n%s: 可以直接粘贴路径；输入 B 打开文件夹选择窗口；输入 0 返回。\n", label)
	path := m.ask("> ")
	if strings.EqualFold(path, "b") {
		selected, err := m.folderDialog(initial)
		if err != nil {
			fmt.Fprintf(m.out, "文件夹窗口失败: %v\n", err)
			return ""
		}
		path = selected
	}
	if path == "0" || path == "" {
		return ""
	}
	return strings.Trim(path, "\"")
}

func (m *console) setGame() {
	path := m.chooseFolder("选择 CS:GO 游戏目录（可选安装根目录或 csgo 目录）", m.cfg.GameDir)
	if path == "" {
		return
	}
	if err := m.cfg.SetGameDir(path); err != nil {
		fmt.Fprintf(m.out, "设置失败: %v\n", err)
		return
	}
	m.save()
	fmt.Fprintf(m.out, "游戏目录: %s\n", m.cfg.GameDir)
}

func (m *console) setLibrary() {
	path := m.chooseFolder("选择存放下载 Demo 的素材库目录（可以包含多级子目录）", m.cfg.LibraryDir)
	if path == "" {
		return
	}
	if err := m.cfg.SetLibraryDir(path); err != nil {
		fmt.Fprintf(m.out, "设置失败: %v\n", err)
		return
	}
	m.save()
	fmt.Fprintf(m.out, "素材库: %s\n", m.cfg.LibraryDir)
}

func sizeMB(n int64) string {
	return fmt.Sprintf("%.1f MB", float64(n)/1024/1024)
}

func (m *console) chooseDemo(game bool) *demomanager.DemoItem {
	var items []demomanager.DemoItem
	var err error
	if game {
		items, err = m.cfg.GameDemos()
	} else {
		items, err = m.cfg.LibraryDemos()
	}
	if err != nil {
		fmt.Fprintf(m.out, "列举 Demo 失败: %v\n", err)
		return nil
	}
	if len(items) == 0 {
		fmt.Fprintln(m.out, "该目录没有找到 .dem 文件。")
		return nil
	}
	const perPage = 15
	page, query := 0, ""
	for !m.closed {
		var visible []int
		for i := range items {
			if query == "" || strings.Contains(strings.ToLower(items[i].Relative), strings.ToLower(query)) {
				visible = append(visible, i)
			}
		}
		pages := (len(visible) + perPage - 1) / perPage
		if pages == 0 {
			pages = 1
		}
		if page >= pages {
			page = pages - 1
		}
		fmt.Fprintf(m.out, "\n共 %d 个 Demo，当前筛选 %d 个，第 %d/%d 页\n", len(items), len(visible), page+1, pages)
		begin := page * perPage
		end := begin + perPage
		if end > len(visible) {
			end = len(visible)
		}
		for _, i := range visible[begin:end] {
			item := items[i]
			fmt.Fprintf(m.out, "[%d] %s  (%s)  语音: %s\n",
				i+1, item.Relative, sizeMB(item.Size), m.cfg.ScanStatus(item.Path, item.Info))
		}
		fmt.Fprintln(m.out, "输入编号选中；n 下一页；p 上一页；s 关键词 搜索；s 清除搜索；0 返回")
		answer := m.ask("> ")
		switch {
		case answer == "0":
			return nil
		case strings.EqualFold(answer, "n"):
			if page < pages-1 {
				page++
			}
		case strings.EqualFold(answer, "p"):
			if page > 0 {
				page--
			}
		case strings.EqualFold(answer, "s") || strings.HasPrefix(strings.ToLower(answer), "s "):
			query = strings.TrimSpace(answer[1:])
			page = 0
		default:
			n, err := strconv.Atoi(answer)
			if err != nil || n < 1 || n > len(items) {
				fmt.Fprintln(m.out, "无效选择")
				continue
			}
			visibleMatch := false
			for _, index := range visible {
				if index == n-1 {
					visibleMatch = true
					break
				}
			}
			if !visibleMatch {
				fmt.Fprintln(m.out, "该编号不在当前筛选结果中")
				continue
			}
			selected := items[n-1]
			fmt.Fprintf(m.out, "选中: %s\n位置: %s\n大小: %s\n", selected.Relative, selected.Path, sizeMB(selected.Size))
			return &selected
		}
	}
	return nil
}

func (m *console) showDemos(game bool) {
	item := m.chooseDemo(game)
	if item == nil {
		return
	}
	fmt.Fprintf(m.out, "已缓存的 Demo 语音状态: %s\n", m.cfg.ScanStatus(item.Path, item.Info))
	outputs, err := m.cfg.ExportedVoices()
	if err != nil {
		fmt.Fprintf(m.out, "读取 WAV 输出失败: %v\n", err)
		return
	}
	matched := demomanager.FindExportedVoice(outputs, *item)
	if len(matched) == 0 {
		fmt.Fprintln(m.out, "尚无同名 Demo 的语音导出记录。")
	} else {
		fmt.Fprintln(m.out, "同名 Demo 的解析输出（如果存在多个同名文件，请核对地图）：")
		for _, v := range matched {
			fmt.Fprintf(m.out, "  地图 %s，语音 %d 包，音轨 %d 个，状态 %s\n",
				v.Map, v.Packets, len(v.Files), v.Status)
			for _, name := range v.Files {
				fmt.Fprintf(m.out, "    %s\n", filepath.Join(v.Dir, name))
			}
		}
	}
	if m.confirm("现在完整扫描选中 Demo 内是否含语音数据包？（较大文件可能耗时）") {
		m.scanSelected(*item)
	}
}

func (m *console) scanSelected(item demomanager.DemoItem) {
	fmt.Fprintf(m.out, "扫描 %s ...\n", item.Path)
	result, err := m.cfg.ScanVoice(item.Path)
	m.save()
	if err != nil {
		fmt.Fprintf(m.out, "扫描失败，不视为无语音: %v\n", err)
		return
	}
	if result.Packets == 0 {
		fmt.Fprintln(m.out, "没有检测到 Demo 内的语音数据包；此结果不表示实际对局无人说话。")
	} else {
		fmt.Fprintf(m.out, "检测到语音: %d 个编码数据包，合计 %d 字节，地图: %s\n",
			result.Packets, result.EncodedSize, result.Map)
	}
}

func (m *console) installDemo() {
	item := m.chooseDemo(false)
	if item == nil {
		return
	}
	if !m.confirm("安装该 Demo 到游戏 csgo 目录？不会覆盖同名文件") {
		return
	}
	file, err := m.cfg.InstallDemo(item.Path, m.configPath)
	if err != nil {
		fmt.Fprintf(m.out, "安装失败: %v\n", err)
		return
	}
	fmt.Fprintf(m.out, "安装完成: %s\n控制台可尝试: playdemo \"%s\"\n", file, strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)))
}

func (m *console) uninstallDemo() {
	records := m.cfg.ManagedInstalls()
	if len(records) == 0 {
		fmt.Fprintln(m.out, "当前游戏目录没有本工具记录的已安装 Demo。原有 Demo 不在卸载范围内。")
		return
	}
	for i, r := range records {
		fmt.Fprintf(m.out, "[%d] %s\n", i+1, r.Destination)
	}
	n, err := strconv.Atoi(m.ask("输入要卸载的编号 (0 返回): "))
	if err != nil || n < 1 || n > len(records) {
		return
	}
	rec := records[n-1]
	if !m.confirm("确定卸载？只有文件内容和安装时完全一致才会删除: " + rec.Destination) {
		return
	}
	if err := m.cfg.UninstallDemo(rec.Destination, m.configPath); err != nil {
		fmt.Fprintf(m.out, "卸载失败: %v\n", err)
		return
	}
	fmt.Fprintln(m.out, "已卸载。素材库的 Demo 完全保留。")
}

func (m *console) importDemo() {
	item := m.chooseDemo(true)
	if item == nil {
		return
	}
	if !m.confirm("复制此游戏 Demo 到素材库根目录？不会删除游戏文件或覆盖同名文件") {
		return
	}
	file, err := m.cfg.ImportGameDemo(item.Path)
	if err != nil {
		fmt.Fprintf(m.out, "导入失败: %v\n", err)
	} else {
		m.save()
		fmt.Fprintf(m.out, "已复制到素材库: %s\n", file)
	}
}

func (m *console) inspectVoice() {
	source := m.ask("检查 [1] 素材库 或 [2] 游戏中的 Demo (0 返回): ")
	if source != "1" && source != "2" {
		return
	}
	item := m.chooseDemo(source == "2")
	if item != nil {
		m.scanSelected(*item)
	}
}

func (m *console) batchScan() {
	answer := m.ask("批量检查 [1] 素材库 或 [2] 游戏中的 Demo (0 返回): ")
	if answer != "1" && answer != "2" {
		return
	}
	var items []demomanager.DemoItem
	var err error
	if answer == "1" {
		items, err = m.cfg.LibraryDemos()
	} else {
		items, err = m.cfg.GameDemos()
	}
	if err != nil {
		fmt.Fprintf(m.out, "读取列表失败: %v\n", err)
		return
	}
	var stale []demomanager.DemoItem
	for _, item := range items {
		if m.cfg.ScanStatus(item.Path, item.Info) == "未检查" {
			stale = append(stale, item)
		}
	}
	if len(stale) == 0 {
		fmt.Fprintln(m.out, "所有列出的 Demo 均有当前文件对应的缓存结果。")
		return
	}
	if !m.confirm(fmt.Sprintf("将逐个完整扫描 %d 个未检查或已变化的 Demo，可能需要较长时间，继续？", len(stale))) {
		return
	}
	success, failed := 0, 0
	for i, item := range stale {
		fmt.Fprintf(m.out, "[%d/%d] %s ... ", i+1, len(stale), item.Relative)
		probe, err := m.cfg.ScanVoice(item.Path)
		if err != nil {
			failed++
			fmt.Fprintf(m.out, "失败: %v\n", err)
		} else {
			success++
			fmt.Fprintf(m.out, "%d 个语音包\n", probe.Packets)
		}
		// Persist partial progress so a long batch does not need to restart.
		m.save()
	}
	fmt.Fprintf(m.out, "扫描结束：成功 %d，失败 %d。\n", success, failed)
}

func (m *console) exportedVoices() {
	items, err := m.cfg.ExportedVoices()
	if err != nil {
		fmt.Fprintf(m.out, "读取语音输出失败: %v\n", err)
		return
	}
	if len(items) == 0 {
		fmt.Fprintln(m.out, "输出目录中暂无 voice.json。先解析 Demo 并选择语音模式。")
		return
	}
	for i, item := range items {
		fmt.Fprintf(m.out, "[%d] %s | %s | %d 语音包 | %d WAV | %s\n",
			i+1, item.Demo, item.Map, item.Packets, len(item.Files), item.Status)
		for _, file := range item.Files {
			fmt.Fprintf(m.out, "      %s\n", filepath.Join(item.Dir, file))
		}
	}
}

func (m *console) analyze() {
	source := m.ask("从 [1] 素材库 或 [2] 游戏目录中选择 Demo 直接解析 (0 返回): ")
	if source != "1" && source != "2" {
		return
	}
	item := m.chooseDemo(source == "2")
	if item == nil {
		return
	}
	fmt.Fprintf(m.out, "回放模式: %s，语音模式: %s，输出: %s\n", m.cfg.ReplayMode, m.cfg.VoiceMode, m.cfg.OutputDir)
	if !m.confirm("现在直接解析选中的原始 Demo？（不需要复制文件）") {
		return
	}
	err := parser.Run(item.Path, parser.Options{
		Mode: m.cfg.ReplayMode, OutputRoot: m.cfg.OutputDir,
		Voice: m.cfg.VoiceMode, VoiceExtractor: m.cfg.VoiceExtractor,
	})
	if err != nil {
		fmt.Fprintf(m.out, "解析失败: %v\n", err)
		return
	}
	fmt.Fprintf(m.out, "解析完成，结果位于: %s\n", m.cfg.OutputDir)
}

func (m *console) settings() {
	for !m.closed {
		fmt.Fprintf(m.out, "\n解析设置\n[1] 回放模式: %s\n[2] 语音模式: %s\n[3] 输出目录: %s\n[4] WAV 提取器: %s\n[0] 返回\n",
			m.cfg.ReplayMode, m.cfg.VoiceMode, m.cfg.OutputDir, m.cfg.VoiceExtractor)
		switch m.ask("> ") {
		case "0":
			return
		case "1":
			switch m.ask("输入 all / pregame / full: ") {
			case "all":
				m.cfg.ReplayMode = parser.ModeAll
			case "pregame":
				m.cfg.ReplayMode = parser.ModePreGame
			case "full":
				m.cfg.ReplayMode = parser.ModeFull
			default:
				fmt.Fprintln(m.out, "未更改")
				continue
			}
		case "2":
			switch answer := m.ask("输入 off / index / split-full / single-full: "); answer {
			case "off", "index", "split-full", "single-full":
				m.cfg.VoiceMode = parser.VoiceMode(answer)
			default:
				fmt.Fprintln(m.out, "未更改")
				continue
			}
		case "3":
			path := m.chooseFolder("解析结果保存到", m.cfg.OutputDir)
			if path == "" {
				continue
			}
			abs, err := filepath.Abs(path)
			if err != nil {
				fmt.Fprintf(m.out, "路径无效: %v\n", err)
				continue
			}
			m.cfg.OutputDir = abs
		case "4":
			input := m.ask("csgove.exe 的完整路径；输入 clear 清空；0 返回: ")
			if input == "0" {
				continue
			}
			if strings.EqualFold(input, "clear") {
				m.cfg.VoiceExtractor = ""
			} else if input != "" {
				m.cfg.VoiceExtractor = strings.Trim(input, "\"")
			}
		default:
			continue
		}
		m.save()
	}
}

func (m *console) run() {
	for !m.closed {
		fmt.Fprintf(m.out, "\n========= CS:GO Demo 管理器 =========\n游戏目录: %s\nDemo 素材库: %s\n输出目录: %s\n回放: %s | 语音: %s\n",
			displayPath(m.cfg.GameDir), displayPath(m.cfg.LibraryDir), m.cfg.OutputDir, m.cfg.ReplayMode, m.cfg.VoiceMode)
		fmt.Fprintln(m.out, "[1] 选择游戏目录")
		fmt.Fprintln(m.out, "[2] 选择 Demo 素材库目录（记住位置）")
		fmt.Fprintln(m.out, "[3] 查看素材库 Demo 与对应语音")
		fmt.Fprintln(m.out, "[4] 查看游戏 Demo 与对应语音")
		fmt.Fprintln(m.out, "[5] 安装 Demo 到游戏")
		fmt.Fprintln(m.out, "[6] 安全卸载本工具安装的 Demo")
		fmt.Fprintln(m.out, "[7] 从游戏复制 Demo 到素材库")
		fmt.Fprintln(m.out, "[8] 扫描指定 Demo 是否含语音")
		fmt.Fprintln(m.out, "[9] 查看已提取的 WAV / 语音索引")
		fmt.Fprintln(m.out, "[10] 直接选择 Demo 解析（无需复制路径）")
		fmt.Fprintln(m.out, "[11] 回放、语音提取与输出设置")
		fmt.Fprintln(m.out, "[12] 批量扫描尚未检查的 Demo 语音")
		fmt.Fprintln(m.out, "[0] 退出")
		switch m.ask("> ") {
		case "0":
			return
		case "1":
			m.setGame()
		case "2":
			m.setLibrary()
		case "3":
			m.showDemos(false)
		case "4":
			m.showDemos(true)
		case "5":
			m.installDemo()
		case "6":
			m.uninstallDemo()
		case "7":
			m.importDemo()
		case "8":
			m.inspectVoice()
		case "9":
			m.exportedVoices()
		case "10":
			m.analyze()
		case "11":
			m.settings()
		case "12":
			m.batchScan()
		default:
			fmt.Fprintln(m.out, "请选择菜单编号")
		}
	}
}

func displayPath(value string) string {
	if value == "" {
		return "（未设置）"
	}
	return value
}

func main() {
	configArg := flag.String("config", "", "custom settings file path (default: user config directory)")
	probePath := flag.String("probe", "", "inspect a single CS:GO demo for voice packets without opening the menu")
	flag.Parse()
	if *probePath != "" {
		result, err := parser.ProbeDemoVoice(*probePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Demo 语音扫描失败: %v\n", err)
			os.Exit(1)
		}
		if result.PacketCount == 0 {
			fmt.Println("Demo 中未检测到语音数据包")
		} else {
			fmt.Printf("Demo 包含 %d 个语音数据包（%d 字节），地图: %s\n", result.PacketCount, result.EncodedBytes, result.Map)
		}
		return
	}
	projectDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	path := *configArg
	if path == "" {
		path, err = demomanager.DefaultConfigPath()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	c, err := demomanager.Load(path, projectDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("设置文件: %s\n", path)
	ui := &console{cfg: c, configPath: path, out: os.Stdout, in: bufio.NewScanner(os.Stdin)}
	ui.run()
}
