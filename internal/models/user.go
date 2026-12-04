package models

import (
	"crypto/subtle"
	"errors"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/up9cloud/gocron2/internal/modules/logger"
	"github.com/up9cloud/gocron2/internal/modules/utils"
)

// MaxPasswordBytes bcrypt 只使用密码的前 72 字节, 超过的部分会被忽略, 所以直接拒绝过长的密码
const MaxPasswordBytes = 72

// ErrPasswordTooLong 密码超过 bcrypt 支持的长度
var ErrPasswordTooLong = errors.New("密码不能超过72个字节")

// 用户model
type User struct {
	Id int `json:"id" xorm:"pk autoincr notnull "`
	// 用户名
	Name string `json:"name" xorm:"varchar(32) notnull unique"`
	// 密码: bcrypt 哈希(60 字符)。旧版本是 32 位 MD5(password+salt), 首次登录成功后会自动升级
	Password string `json:"-" xorm:"varchar(100) notnull "`
	// 旧版 MD5 方案的盐值, bcrypt 自带盐, 新密码此字段为空
	Salt      string    `json:"-" xorm:"varchar(6) notnull default ''"`
	Email     string    `json:"email" xorm:"varchar(50) notnull unique default '' "` // 邮箱
	Created   time.Time `json:"created" xorm:"datetime notnull created"`
	Updated   time.Time `json:"updated" xorm:"datetime updated"`
	IsAdmin   int8      `json:"is_admin" xorm:"tinyint notnull default 0"` // 是否是管理员 2:超级管理员 1:管理员 0:普通用户
	Status    Status    `json:"status" xorm:"tinyint notnull default 1"`   // 1: 正常 0:禁用
	BaseModel `json:"-" xorm:"-"`
}

// 新增
func (user *User) Create() (insertId int, err error) {
	user.Status = Enabled
	hash, err := hashPassword(user.Password)
	if err != nil {
		return 0, err
	}
	user.Password = hash
	user.Salt = ""

	_, err = Db.Insert(user)
	if err == nil {
		insertId = user.Id
	}

	return
}

// 更新
func (user *User) Update(id int, data CommonMap) (int64, error) {
	return Db.Table(user).ID(id).Update(map[string]interface{}(data))
}

func (user *User) UpdatePassword(id int, password string) (int64, error) {
	hash, err := hashPassword(password)
	if err != nil {
		return 0, err
	}

	return user.Update(id, CommonMap{"password": hash, "salt": ""})
}

// 删除
func (user *User) Delete(id int) (int64, error) {
	return Db.ID(id).Delete(user)
}

// 禁用
func (user *User) Disable(id int) (int64, error) {
	return user.Update(id, CommonMap{"status": Disabled})
}

// 激活
func (user *User) Enable(id int) (int64, error) {
	return user.Update(id, CommonMap{"status": Enabled})
}

// 验证用户名和密码, 成功时 user 中是该用户的数据
func (user *User) Match(username, password string) bool {
	where := "(name = ? OR email = ?) AND status = ? "
	found, err := Db.Where(where, username, username, Enabled).Get(user)
	if err != nil {
		logger.Error("查询用户失败: ", err)
		return false
	}
	if !found {
		// 用户不存在时也做一次等价的哈希运算, 避免通过响应时间判断用户名是否存在
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return false
	}
	if len(password) > MaxPasswordBytes {
		return false
	}

	if isLegacyHash(user) {
		// 旧版 MD5+salt 校验
		legacy := utils.Md5(password + user.Salt)
		if subtle.ConstantTimeCompare([]byte(legacy), []byte(user.Password)) != 1 {
			return false
		}
		// 校验通过, 立即升级为 bcrypt。升级失败不影响本次登录
		if _, err := user.UpdatePassword(user.Id, password); err != nil {
			logger.Warn("升级用户密码哈希失败: ", err)
		} else {
			logger.Infof("用户 %s 的密码已升级为 bcrypt", user.Name)
		}
		return true
	}

	return bcrypt.CompareHashAndPassword([]byte(user.Password), []byte(password)) == nil
}

// 获取用户详情
func (user *User) Find(id int) error {
	_, err := Db.ID(id).Get(user)

	return err
}

// 用户名是否存在
func (user *User) UsernameExists(username string, uid int) (int64, error) {
	if uid > 0 {
		return Db.Where("name = ? AND id != ?", username, uid).Count(user)
	}

	return Db.Where("name = ?", username).Count(user)
}

// 邮箱地址是否存在
func (user *User) EmailExists(email string, uid int) (int64, error) {
	if uid > 0 {
		return Db.Where("email = ? AND id != ?", email, uid).Count(user)
	}

	return Db.Where("email = ?", email).Count(user)
}

func (user *User) List(params CommonMap) ([]User, error) {
	user.parsePageAndPageSize(params)
	list := make([]User, 0)
	err := Db.Desc("id").Limit(user.PageSize, user.pageLimitOffset()).Find(&list)

	return list, err
}

func (user *User) Total() (int64, error) {
	return Db.Count(user)
}

// CountSuperAdmin 统计启用状态的超级管理员数量(用于防止删除/禁用最后一个超级管理员)
func (user *User) CountSuperAdmin() (int64, error) {
	return Db.Where("is_admin = ? AND status = ?", 2, Enabled).Count(new(User))
}

// 旧版哈希: 32 位十六进制 MD5 且有盐值
func isLegacyHash(u *User) bool {
	return u.Salt != "" && len(u.Password) == 32
}

func hashPassword(password string) (string, error) {
	if len(password) > MaxPasswordBytes {
		return "", ErrPasswordTooLong
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}

	return string(hash), nil
}

var (
	dummyOnce sync.Once
	dummyBuf  []byte
)

func dummyHash() []byte {
	dummyOnce.Do(func() {
		dummyBuf, _ = bcrypt.GenerateFromPassword([]byte("gocron2-dummy-password"), bcrypt.DefaultCost)
	})

	return dummyBuf
}
