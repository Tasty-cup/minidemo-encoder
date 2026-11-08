package encoder

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	ilog "github.com/hx-w/minidemo-encoder/internal/logger"
)

const __MAGIC__ int32 = -559038737
const __FORMAT_VERSION__ int8 = 2
const FIELDS_ORIGIN int32 = 1 << 0
const FIELDS_ANGLES int32 = 1 << 1
const FIELDS_VELOCITY int32 = 1 << 2

var bufMap map[string]*bytes.Buffer = make(map[string]*bytes.Buffer)
var PlayerFramesMap map[string][]FrameInfo = make(map[string][]FrameInfo)

var saveDir string = "./output"

func HasPlayerHeader(playerName string) bool {
	buf := bufMap[playerName]
	return buf != nil && buf.Len() > 0
}

// Reset separates independent full/pregame conversions in one process.
func Reset() {
	bufMap = make(map[string]*bytes.Buffer)
	PlayerFramesMap = make(map[string][]FrameInfo)
}

func init() {
	if ok, _ := PathExists(saveDir); !ok {
		os.Mkdir(saveDir, os.ModePerm)
		ilog.InfoLogger.Println("创建输出目录：", saveDir)
	}
}

// SetSaveDir 设置输出目录
func SetSaveDir(dir string) {
	saveDir = dir
	// 确保目录存在
	if ok, _ := PathExists(saveDir); !ok {
		err := os.MkdirAll(saveDir, os.ModePerm)
		if err != nil {
			ilog.ErrorLogger.Println("创建输出目录失败:", err.Error())
		} else {
			ilog.InfoLogger.Println("创建输出目录：", saveDir)
		}
	}
}

func InitPlayer(initFrame FrameInitInfo) {
	if bufMap[initFrame.PlayerName] == nil {
		bufMap[initFrame.PlayerName] = new(bytes.Buffer)
	} else {
		bufMap[initFrame.PlayerName].Reset()
	}
	// step.1 MAGIC NUMBER
	WriteToBuf(initFrame.PlayerName, __MAGIC__)

	// step.2 VERSION
	WriteToBuf(initFrame.PlayerName, __FORMAT_VERSION__)

	// step.3 timestamp
	WriteToBuf(initFrame.PlayerName, int32(time.Now().Unix()))

	// step.4 name length
	WriteToBuf(initFrame.PlayerName, int8(len(initFrame.PlayerName)))

	// step.5 name
	WriteToBuf(initFrame.PlayerName, []byte(initFrame.PlayerName))

	// step.6 initial position
	for idx := 0; idx < 3; idx++ {
		WriteToBuf(initFrame.PlayerName, float32(initFrame.Position[idx]))
	}

	// step.7 initial angle
	for idx := 0; idx < 2; idx++ {
		WriteToBuf(initFrame.PlayerName, initFrame.Angles[idx])
	}
}

// SetInitialFrame makes the .rec header match the first surviving frame after trimming.
func SetInitialFrame(playerName string, frame FrameInfo) {
	InitPlayer(FrameInitInfo{PlayerName: playerName, Position: frame.Origin, Angles: frame.PredictedAngles})
}

func validateFilePlayerName(name string) error {
	if len([]byte(name)) > 127 || name == "" || name == "." || name == ".." {
		return fmt.Errorf("invalid REC player name: %q", name)
	}
	if strings.ContainsAny(name, "<>:\\/\"|?*") || strings.HasSuffix(name, ".") ||
		strings.HasSuffix(name, " ") || filepath.Base(name) != name {
		return fmt.Errorf("unsafe REC player file name: %q", name)
	}
	upper := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	if upper == "CON" || upper == "PRN" || upper == "AUX" || upper == "NUL" ||
		(len(upper) == 4 && (strings.HasPrefix(upper, "COM") || strings.HasPrefix(upper, "LPT")) &&
			upper[3] >= '1' && upper[3] <= '9') {
		return fmt.Errorf("reserved Windows player file name: %q", name)
	}
	return nil
}

func WriteToRecFile(playerName string, roundNum int32, teamSide string) error {
	frames := PlayerFramesMap[playerName]
	if err := ValidateFrames(playerName, frames); err != nil {
		ilog.ErrorLogger.Printf("REC 校验失败 [%s]: %s\n", playerName, err)
		return err
	}
	if err := validateFilePlayerName(playerName); err != nil {
		return err
	}
	roundDir := fmt.Sprintf("%s/round%d", saveDir, roundNum)
	teamDir := fmt.Sprintf("%s/%s", roundDir, teamSide)

	if ok, _ := PathExists(teamDir); !ok {
		err := os.MkdirAll(teamDir, os.ModePerm)
		if err != nil {
			ilog.ErrorLogger.Println("创建目录失败:", err.Error())
			return err
		}
	}

	fileName := fmt.Sprintf("%s/%s.rec", teamDir, playerName)
	tmpName := fileName + ".tmp"
	file, err := os.Create(tmpName)
	if err != nil {
		ilog.ErrorLogger.Println("文件创建失败:", err.Error())
		return err
	}
	// step.8 tick count
	var tickCount int32 = int32(len(frames))
	WriteToBuf(playerName, tickCount)

	// step.9 bookmark count
	WriteToBuf(playerName, int32(0))

	// step.10 all bookmark
	// ignore

	// step.11 all tick frame
	for _, frame := range PlayerFramesMap[playerName] {
		WriteToBuf(playerName, frame.PlayerButtons)
		WriteToBuf(playerName, frame.PlayerImpulse)

		// ActualVelocity (3 floats)
		for idx := 0; idx < 3; idx++ {
			WriteToBuf(playerName, frame.ActualVelocity[idx])
		}

		// PredictedVelocity (3 floats)
		for idx := 0; idx < 3; idx++ {
			WriteToBuf(playerName, frame.PredictedVelocity[idx])
		}

		// PredictedAngles (2 floats)
		for idx := 0; idx < 2; idx++ {
			WriteToBuf(playerName, frame.PredictedAngles[idx])
		}

		// Origin (3 floats)
		for idx := 0; idx < 3; idx++ {
			WriteToBuf(playerName, frame.Origin[idx])
		}

		WriteToBuf(playerName, frame.CSWeaponID)
		WriteToBuf(playerName, frame.PlayerSubtype)
		WriteToBuf(playerName, frame.PlayerSeed)
		WriteToBuf(playerName, frame.AdditionalFields)

		// 附加信息
		if frame.AdditionalFields&FIELDS_ORIGIN != 0 {
			for idx := 0; idx < 3; idx++ {
				WriteToBuf(playerName, frame.AtOrigin[idx])
			}
		}
		if frame.AdditionalFields&FIELDS_ANGLES != 0 {
			for idx := 0; idx < 3; idx++ {
				WriteToBuf(playerName, frame.AtAngles[idx])
			}
		}
		if frame.AdditionalFields&FIELDS_VELOCITY != 0 {
			for idx := 0; idx < 3; idx++ {
				WriteToBuf(playerName, frame.AtVelocity[idx])
			}
		}
	}

	// 写入文件
	_, writeErr := file.Write(bufMap[playerName].Bytes())
	closeErr := file.Close()
	if writeErr != nil || closeErr != nil {
		if writeErr != nil {
			ilog.ErrorLogger.Printf("写入文件失败 [%s]: %s\n", fileName, writeErr.Error())
		} else {
			ilog.ErrorLogger.Printf("关闭文件失败 [%s]: %s\n", fileName, closeErr.Error())
		}
		os.Remove(tmpName)
		return fmt.Errorf("write REC %s: write=%v close=%v", fileName, writeErr, closeErr)
	}
	if err := os.Rename(tmpName, fileName); err != nil {
		ilog.ErrorLogger.Printf("提交 REC 文件失败 [%s]: %s\n", fileName, err.Error())
		os.Remove(tmpName)
		return err
	}

	// 清理内存
	delete(PlayerFramesMap, playerName)

	// 输出更简洁的日志
	teamName := "T"
	if strings.EqualFold(teamSide, "ct") {
		teamName = "CT"
	}
	ilog.InfoLogger.Printf("    ✓ %s (%s) - %d 帧", playerName, teamName, tickCount)
	return nil
}
