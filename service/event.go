package service

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/google/go-github/v69/github"
	md "github.com/nao1215/markdown"
	"github.com/spf13/viper"
	"github.com/xuri/excelize/v2"

	"github.com/nbtca/saturday/model"
	"github.com/nbtca/saturday/repo"
	"github.com/nbtca/saturday/util"

	"gopkg.in/gomail.v2"
)

type EventService struct{}

// ExportMetadata contains metadata information for Excel export
type ExportMetadata struct {
	ExportTime time.Time
	UserId     string
	UserRole   string
	StartTime  string
	EndTime    string
	Status     string
	Order      string
}

func (service EventService) GetEventById(id int64) (model.Event, error) {
	return service.GetEventByKey(fmt.Sprint(id))
}

func (service EventService) GetEventByKey(key string) (model.Event, error) {
	event, err := repo.GetEventByKey(key)
	if err != nil {
		return model.Event{}, util.
			MakeServiceError(http.StatusInternalServerError).
			SetMessage(err.Error())
	}
	if event.EventId == 0 {
		return model.Event{}, util.
			MakeServiceError(http.StatusUnprocessableEntity).
			SetMessage("Validation Failed")
	}
	return event, nil
}

func (service EventService) ExportEventToXlsx(f repo.EventFilter, startTime, endTime string, metadata ExportMetadata) (*excelize.File, error) {
	events, err := repo.GetClosedEventsByTimeRange(f, startTime, endTime)
	if err != nil {
		return nil, err
	}
	eventsExported := make([]model.EventExported, len(events))
	for i, v := range events {
		eventsExported[i] = model.EventExported{
			EventId:     v.Event.Number,
			UserID:      v.Member.UserID.String,
			EventSize:   v.Event.Size,
			EventStatus: v.Event.Status,
			CreatedAt:   v.Event.GmtCreate,
			ClosedAt:    v.Event.GmtModified,
		}
		eventsExported[i].ClosedByUserID = v.Admin.UserID.String
	}
	const MaxHour = 8
	groupedByMember := make(map[string]model.EventExportedGroupedByMember)
	for _, event := range eventsExported {
		userID := event.UserID
		if _, exists := groupedByMember[userID]; !exists {
			groupedByMember[userID] = model.EventExportedGroupedByMember{
				UserID: event.UserID,
				Hour:   2, // Base hour for each member
			}
		}
		group := groupedByMember[userID]
		sizeHour := EventSizeToHour(event.EventSize) // Increment hour count for each event
		if sizeHour > 0 {
			group.Hour += sizeHour
		} else {
			group.Hour += 0.5 // Default increment for unknown sizes
		}
		if group.Hour > MaxHour {
			group.Hour = MaxHour // Cap the hour count at MaxHour
		}
		groupedByMember[userID] = group
	}

	result := make([]model.EventExportedGroupedByMember, 0, len(groupedByMember))
	for _, grouped := range groupedByMember {
		result = append(result, grouped)
	}

	excelFile := excelize.NewFile()
	defer func() {
		if err := excelFile.Close(); err != nil {
			fmt.Println(err)
		}
	}()

	// Create grouped by member sheet first
	groupedByMemberSheet := "工时汇总"
	groupedIndex, err := excelFile.NewSheet(groupedByMemberSheet)
	if err != nil {
		util.Logger.Error(err)
		return nil, err
	}
	excelFile.SetSheetRow(groupedByMemberSheet, "A1", &[]any{"用户 ID", "时长"})
	for i, e := range result {
		excelFile.SetSheetRow(groupedByMemberSheet, fmt.Sprintf("A%d", i+2), &[]any{e.UserID, e.Hour})
	}
	overAllSheet := "事件明细"
	if _, err = excelFile.NewSheet(overAllSheet); err != nil {
		return nil, err
	}
	excelFile.SetSheetRow(overAllSheet, "A1", &[]any{"用户 ID", "事件编号", "工作量", "事件状态", "创建时间", "关闭时间", "审核用户 ID"})
	for i, e := range eventsExported {
		excelFile.SetSheetRow(overAllSheet, fmt.Sprintf("A%d", i+2), &[]any{e.UserID, e.EventId, e.EventSize, e.EventStatus, e.CreatedAt, e.ClosedAt, e.ClosedByUserID})
	}
	// Create metadata sheet last
	metadataSheet := "导出信息"
	_, err = excelFile.NewSheet(metadataSheet)
	if err != nil {
		util.Logger.Error(err)
		return nil, err
	}

	// Fill metadata sheet
	if err := service.fillMetadataSheet(excelFile, metadataSheet, metadata, len(eventsExported)); err != nil {
		util.Logger.Error(err)
		return nil, err
	}

	// Delete default Sheet1
	excelFile.DeleteSheet("Sheet1")

	// Set grouped by member sheet as active sheet (first sheet)
	excelFile.SetActiveSheet(groupedIndex)
	return excelFile, nil
}

func (service EventService) GetMemberEvents(f repo.EventFilter, userID string) ([]model.Event, error) {
	return repo.GetMemberEvents(f, userID)
}

func (service EventService) GetClientEvents(f repo.EventFilter, clientUserID string) ([]model.Event, error) {
	return repo.GetClientEvents(f, clientUserID)
}

func (service EventService) GetPublicEventById(id string, viewer model.Identity) (model.PublicEvent, error) {
	event, err := service.GetEventByKey(id)
	if err != nil {
		return model.PublicEvent{}, err
	}
	return RepairSummary(event, viewer), nil
}

func (service EventService) GetPublicEvents(f repo.EventFilter) ([]model.PublicEvent, error) {
	events, err := repo.GetEvents(f)
	if err != nil {
		return nil, err
	}
	publicEvents := make([]model.PublicEvent, len(events))
	for i, v := range events {
		publicEvents[i] = RepairSummary(v, f.Viewer)
	}
	return publicEvents, nil
}

func (service EventService) GetPublicEventsWithCount(f repo.EventFilter) ([]model.PublicEvent, int64, error) {
	events, err := service.GetPublicEvents(f)
	if err != nil {
		return nil, 0, err
	}
	count, err := repo.CountEvents(f)
	if err != nil {
		return nil, 0, err
	}
	return events, count, nil
}

func (service EventService) GetMemberEventsWithCount(f repo.EventFilter, userID string) ([]model.Event, int64, error) {
	events, err := repo.GetMemberEvents(f, userID)
	if err != nil {
		return nil, 0, err
	}
	count, err := repo.CountMemberEvents(f, userID)
	if err != nil {
		return nil, 0, err
	}
	return events, count, nil
}

func (service EventService) GetClientEventsWithCount(f repo.EventFilter, clientUserID string) ([]model.Event, int64, error) {
	events, err := repo.GetClientEvents(f, clientUserID)
	if err != nil {
		return nil, 0, err
	}
	count, err := repo.CountClientEvents(f, clientUserID)
	if err != nil {
		return nil, 0, err
	}
	return events, count, nil
}

func (service EventService) CreateEvent(event *model.Event) error {
	identity := model.Identity{

		ClientUserID: event.RequesterID,
		Role:         "client",
	}
	// Persist the repair and its first history entry together.
	if err := service.Act(event, identity, util.Create); err != nil {
		return err
	}
	return nil
}

func (service EventService) Accept(event *model.Event, identity model.Identity) error {
	if err := service.Act(event, identity, util.Accept); err != nil {
		return err
	}
	return nil
}

// External messages contain no identities, free text, photos, or contact details.
func repairNotification(l model.EventLog) ([]byte, error) {
	return json.Marshal(map[string]any{"event_id": l.EventId, "action": l.Action, "gmt_create": l.GmtCreate})
}

func notifyQueue(l model.EventLog) {
	producer := util.GetNSQProducer()
	if producer == nil {
		return
	}
	payload, err := repairNotification(l)
	if err != nil || producer.Publish(util.EventTopic(), payload) != nil {
		util.Logger.Warn("repair notification failed")
	}
}

func notifyMail(e model.Event, l model.EventLog) {
	send := func(subject string, client bool) {
		if subject == "" {
			return
		}
		user, err := LogtoServiceApp.FetchUserById(subject)
		if err != nil || user.PrimaryEmail == "" {
			return
		}
		title, body := repairEmail(e, client)
		m := gomail.NewMessage()
		m.SetHeader("To", user.PrimaryEmail)
		m.SetHeader("Subject", title)
		m.SetBody("text/plain", body)
		if util.SendMail(m) != nil {
			util.Logger.Warn("repair email failed")
		}
	}
	action := util.Action(l.Action)
	if action == util.Create || action == util.Accept || action == util.Close {
		if c, err := ClientServiceApp.GetClientByUserID(e.RequesterID); err == nil {
			send(c.LogtoId, true)
		}
	}
	if action == util.Create {
		members, err := repo.GetMembersWithNotificationEnabled(model.NotifNewEventCreated)
		if err != nil {
			util.Logger.Warn("repair recipients unavailable")
			return
		}
		for _, m := range members {
			send(m.LogtoId, false)
		}
		return
	}
	id := e.AssigneeID
	if action == util.Drop {
		id = l.ActorID
	}
	if id == "" {
		return
	}
	m, err := repo.GetActiveMemberByUserID(id)
	if err != nil || (m.Role != "member" && m.Role != "admin") {
		return
	}
	prefs := m.GetNotificationPreferences()
	switch action {
	case util.Accept:
		if prefs.EventAssignedToMe {
			send(m.LogtoId, false)
		}
	case util.Drop, util.Commit, util.AlterCommit, util.Cancel, util.Reject, util.Close:
		if prefs.EventStatusChanged {
			send(m.LogtoId, false)
		}
	}
}

func getEventStatusText(status string) string {
	statusTextMap := map[string]string{
		util.Open:      "待处理",
		util.Accepted:  "维修中",
		util.Committed: "维修中",
		util.Closed:    "已完成",
		util.Cancelled: "已取消",
	}
	if text, ok := statusTextMap[status]; ok {
		return text
	}
	return status
}

func repairEmail(e model.Event, client bool) (string, string) {
	host := viper.GetString("web.hostname")
	if host == "" {
		host = "nbtca.space"
	}
	path := "/repair/admin?eventid="
	if client {
		path = "/repair/ticket-detail?eventId="
	}
	title := fmt.Sprintf("维修工单 #%d - %s", e.EventId, getEventStatusText(e.Status))
	return title, fmt.Sprintf("%s\n请登录查看工单详情。\nhttps://%s%s%d", title, host, path, e.EventId)
}

func RenderEventToMarkdownString(event *model.Event) string {
	body := md.NewMarkdown(new(bytes.Buffer)).H2(fmt.Sprintf("Repair #%d", event.EventId))
	body.PlainText(fmt.Sprintf("Status: %s", event.Status))
	mermaidDiagram := `flowchart LR
	A[Open] --> |Drop| B[Canceled]
	A --> |Accept| C[Accepted]
	C --> |Commit| D[Committed]
	D --> |AlterCommit| D
	D --> |Approve| E[Closed]
	D --> |Reject| C`

	buf := new(bytes.Buffer)
	m := md.NewMarkdown(buf)
	m.LF()
	m.LF()
	m.PlainText("You can update event status by commenting on this Issue:")
	m.BulletList(
		"`@nbtca-bot accept` will accept this ticket",
		"`@nbtca-bot drop` will drop your previous accept",
		"`@nbtca-bot commit` will submit this ticket for admin approval",
		"`@nbtca-bot reject` will send this ticket back to assignee",
		"`@nbtca-bot close` will close this ticket as completed",
	)
	m.CodeBlocks(md.SyntaxHighlightMermaid, mermaidDiagram)
	m.Blockquote("Get more detailed documentation at [docs.nbtca.space/repair/weekend](http://docs.nbtca.space/repair/weekend.html)")

	body.Details("nbtca-bot commands", m.String())
	return body.String()
}

func RenderEventToGithubIssue(event *model.Event, issueNumber int, issueRequest *github.IssueRequest) (*github.Issue, *github.Response, error) {
	bodyString := RenderEventToMarkdownString(event)
	issueRequest.Body = &bodyString
	title := fmt.Sprintf("Repair #%d", event.EventId)
	issueRequest.Title = &title
	return util.EditIssue(issueNumber, issueRequest)
}

func syncEventActionToGithubIssue(event *model.Event, eventLog model.EventLog) error {
	if util.Action(eventLog.Action) == util.Create {
		bodyString := RenderEventToMarkdownString(event)
		title := fmt.Sprintf("Repair #%d", event.EventId)
		issue, _, err := util.CreateIssue(&github.IssueRequest{
			Title:  &title,
			Body:   &bodyString,
			Labels: &[]string{"ticket"},
		})
		if err != nil {
			return err
		}
		event.GithubIssueId = sql.NullInt64{
			Valid: true,
			Int64: int64(*issue.ID),
		}
		event.GithubIssueNumber = sql.NullInt64{
			Valid: true,
			Int64: int64(*issue.Number),
		}

		return nil
	}

	if !event.GithubIssueId.Valid {
		return fmt.Errorf("event.GithubIssueId is not valid")
	}

	if _, _, err := RenderEventToGithubIssue(event, int(event.GithubIssueNumber.Int64), &github.IssueRequest{}); err != nil {
		return err
	}
	commentBody := fmt.Sprintf("Repair #%d · %s", event.EventId, eventLog.Action)
	_, _, err := util.CreateIssueComment(int(event.GithubIssueNumber.Int64), &github.IssueComment{
		Body: &commentBody,
	})
	if err != nil {
		return err
	}

	var readyForReviewLabel = "ready for review"
	var acceptedLabel = "accepted"

	if util.Action(eventLog.Action) == util.Close {
		if _, _, err := util.CloseIssue(int(event.GithubIssueNumber.Int64), "completed"); err != nil {
			return err
		}
	} else if util.Action(eventLog.Action) == util.Cancel {
		if _, _, err := util.CloseIssue(int(event.GithubIssueNumber.Int64), "not_planned"); err != nil {
			return err
		}
	} else if util.Action(eventLog.Action) == util.Accept {
		_, _, err = util.AddIssueLabels(int(event.GithubIssueId.Int64), []string{acceptedLabel})
		if err != nil {
			util.Logger.Error("add issue labels failed: ", err)
		}
	} else if util.Action(eventLog.Action) == util.Commit {
		_, _, err = util.AddIssueLabels(int(event.GithubIssueId.Int64), []string{readyForReviewLabel})
		if err != nil {
			util.Logger.Error("add issue labels failed: ", err)
		}
	} else if util.Action(eventLog.Action) == util.Drop {
		_, err = util.RemoveIssueLabel(int(event.GithubIssueId.Int64), acceptedLabel)
		if err != nil {
			util.Logger.Error("remove issue labels failed: ", err)
		}
	} else if util.Action(eventLog.Action) == util.Reject {
		_, err = util.RemoveIssueLabel(int(event.GithubIssueId.Int64), readyForReviewLabel)
		if err != nil {
			util.Logger.Error("remove issue labels failed: ", err)
		}
	}
	return nil
}

/*
this function validates the action and then perform action to the event.
it also persists the event and event log.
*/
func (service EventService) Act(event *model.Event, identity model.Identity, action util.Action, description ...string) error {
	handler := util.MakeEventActionHandler(action, event, identity)
	if err := handler.ValidateAction(); err != nil {
		util.Logger.Error("validate action failed: ", err)
		return err
	}
	for _, d := range description {
		handler.Description = fmt.Sprint(handler.Description, d)
	}

	log := handler.Handle()

	// persist event
	var persistErr error
	if action == util.Create {
		persistErr = repo.CreateEvent(event, &log)
	} else {
		persistErr = repo.UpdateEvent(event, &log)
	}
	if persistErr != nil {
		return persistErr
	}
	// append log
	event.Logs = append(event.Logs, log)

	PublishRepair(repo.RepairChange{Event: *event, Log: log})
	return nil
}

type PhotoUpload struct {
	File io.ReadSeeker
	Size int64
}

var ErrPhotoStorage = errors.New("failed to store photos")

const (
	maxPhotoSize      = 5 << 20
	maxPhotosPerEvent = 20
)

func isPhotoEditable(status string) bool {
	return status == util.Accepted || status == util.Committed
}

func isPhotoOwner(event model.Event, identity model.Identity) bool {
	return identity.Role == "admin" || (identity.Id != "" && event.AssigneeID == identity.Id)
}

func checkPhotoCapacity(status string, count, adding int) error {
	if !isPhotoEditable(status) {
		return errors.New("photos can only be added to accepted or committed events")
	}
	if count+adding > maxPhotosPerEvent {
		return fmt.Errorf("an event can have at most %d photos", maxPhotosPerEvent)
	}
	return nil
}

func ValidatePhotoUpload(event model.Event, identity model.Identity, files []PhotoUpload) ([]string, error) {
	if !isPhotoOwner(event, identity) {
		return nil, errors.New("only the assigned member or an admin can add photos")
	}
	if len(files) == 0 {
		return nil, errors.New("no photos")
	}
	if err := checkPhotoCapacity(event.Status, len(event.Photos), len(files)); err != nil {
		return nil, err
	}
	types := make([]string, len(files))
	head := make([]byte, 512)
	for i, f := range files {
		if f.Size > maxPhotoSize {
			return nil, fmt.Errorf("photo %d exceeds 5 MB", i+1)
		}
		n, err := io.ReadFull(f.File, head)
		if err != nil && err != io.ErrUnexpectedEOF {
			return nil, err
		}
		if _, err := f.File.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		types[i] = http.DetectContentType(head[:n])
		if !slices.Contains([]string{"image/webp", "image/jpeg"}, types[i]) {
			return nil, fmt.Errorf("photo %d is %s, expected webp or jpeg", i+1, types[i])
		}
	}
	return types, nil
}

func (service EventService) AddPhotos(event *model.Event, identity model.Identity, files []PhotoUpload) error {
	types, err := ValidatePhotoUpload(*event, identity, files)
	if err != nil {
		return err
	}
	photos := make([]model.EventPhoto, 0, len(files))
	removeUploaded := func() {
		keys := make([]string, len(photos))
		for i, p := range photos {
			keys[i] = p.ObjectKey
		}
		if len(keys) > 0 {
			if err := util.Photos.Delete(keys...); err != nil {
				util.Logger.Error("delete orphan photos failed: ", err)
			}
		}
	}
	for i, f := range files {
		key := util.PhotoKey(event.EventId, types[i])
		if err := util.Photos.Put(key, types[i], f.File); err != nil {
			removeUploaded()
			return fmt.Errorf("%w: %w", ErrPhotoStorage, err)
		}
		photos = append(photos, model.EventPhoto{EventId: event.EventId, ObjectKey: key, UploaderID: identity.Id, GmtCreate: util.GetDate()})
	}
	var rejected error
	err = repo.CreateEventPhotos(event.EventId, photos, func(status string, count int) error {
		rejected = checkPhotoCapacity(status, count, len(photos))
		return rejected
	})
	if err != nil {
		removeUploaded()
		if rejected != nil {
			return rejected
		}
		return fmt.Errorf("%w: %w", ErrPhotoStorage, err)
	}
	return nil
}

func (service EventService) RemovePhoto(event model.Event, identity model.Identity, photoId int64) error {
	if !isPhotoOwner(event, identity) {
		return errors.New("only the assigned member or an admin can remove photos")
	}
	key, err := repo.DeleteEventPhoto(event.EventId, photoId, func(status string) error {
		if !isPhotoEditable(status) {
			return errors.New("photos can only be removed from accepted or committed events")
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err := util.Photos.Delete(key); err != nil {
		util.Logger.Error("delete removed photo failed: ", err)
	}
	return nil
}

func LoadPhotos(event *model.Event) error {
	photos, err := repo.GetEventPhotos(event.EventId)
	if err != nil {
		return err
	}
	event.Photos = photos
	return SignPhotos(event)
}

func SignPhotos(event *model.Event) error {
	for i := range event.Photos {
		url, err := util.Photos.SignURL(event.Photos[i].ObjectKey)
		if err != nil {
			return err
		}
		event.Photos[i].Url = url
	}
	return nil
}

func ValidateEventSize(size string) error {
	// size can be one of xs,s,m,l,xl
	if size != "xs" && size != "s" && size != "m" && size != "l" && size != "xl" {
		return fmt.Errorf("size %s is not valid", size)
	}
	return nil
}

func EventSizeToHour(size string) float64 {
	// size can be one of xs,s,m,l,xl
	switch size {
	case "xs":
		return 0.5
	case "s":
		return 1
	case "m":
		return 2
	case "l":
		return 4
	case "xl":
		return 8
	default:
		return 0
	}
}

// formatMetadataDate formats date string for metadata display
func formatMetadataDate(dateStr string) string {
	t, err := time.Parse("2006-01-02T15:04:05Z", dateStr)
	if err != nil {
		// Try other formats
		t, err = time.Parse("2006-01-02", dateStr)
		if err != nil {
			return dateStr
		}
	}
	return t.Format("2006年01月02日")
}

// getStatusText returns Chinese description for status
func getStatusText(status string) string {
	if status == "" {
		return "全部"
	}
	statusMap := map[string]string{
		"open":      "待处理",
		"accepted":  "已接受",
		"committed": "已提交",
		"closed":    "已关闭",
		"cancelled": "已取消",
	}
	if text, ok := statusMap[status]; ok {
		return text
	}
	return status
}

// fillMetadataSheet fills the metadata sheet with export information
func (service EventService) fillMetadataSheet(
	f *excelize.File,
	sheetName string,
	metadata ExportMetadata,
	recordCount int,
) error {
	// Set title style
	titleStyle, _ := f.NewStyle(&excelize.Style{
		Font:      &excelize.Font{Bold: true, Family: "Calibri", Size: 14},
		Fill:      excelize.Fill{Type: "pattern", Color: []string{"#4472C4"}, Pattern: 1},
		Alignment: &excelize.Alignment{Horizontal: "center", Vertical: "center"},
	})

	headerStyle, _ := f.NewStyle(&excelize.Style{
		Font: &excelize.Font{Bold: true, Family: "Calibri", Size: 11},
		Fill: excelize.Fill{Type: "pattern", Color: []string{"#D9E1F2"}, Pattern: 1},
	})

	// Set column width
	f.SetColWidth(sheetName, "A", "A", 20)
	f.SetColWidth(sheetName, "B", "B", 40)

	// Main title
	f.MergeCell(sheetName, "A1", "B1")
	f.SetCellValue(sheetName, "A1", "维修记录导出元数据")
	f.SetCellStyle(sheetName, "A1", "B1", titleStyle)
	f.SetRowHeight(sheetName, 1, 25)

	// Fill data
	data := [][]interface{}{
		{"导出时间", metadata.ExportTime.Format("2006-01-02 15:04:05")},
		{"导出用户ID", metadata.UserId},
		{"导出用户角色", metadata.UserRole},
		{"", ""}, // Empty row
		{"时间范围(开始)", formatMetadataDate(metadata.StartTime)},
		{"时间范围(结束)", formatMetadataDate(metadata.EndTime)},
		{"筛选状态", getStatusText(metadata.Status)},
		{"排序方式", metadata.Order},
		{"", ""}, // Empty row
		{"导出记录总数", recordCount},
	}

	row := 2
	for _, item := range data {
		if item[0] == "" {
			row++
			continue
		}
		cell := fmt.Sprintf("A%d", row)
		f.SetCellValue(sheetName, cell, item[0])
		f.SetCellStyle(sheetName, cell, cell, headerStyle)

		cell = fmt.Sprintf("B%d", row)
		f.SetCellValue(sheetName, cell, item[1])
		row++
	}

	return nil
}

var EventServiceApp = EventService{}

// PublishRepair runs existing integrations only after a new command commits.
func PublishRepair(change repo.RepairChange) {
	e, l := change.Event, change.Log
	if viper.GetString("github.token") != "" {
		if err := syncEventActionToGithubIssue(&e, l); err != nil {
			util.Logger.Warn("repair saved but GitHub sync failed")
		} else if l.Action == string(util.Create) {
			if err := repo.LinkRepairIssue(e); err != nil {
				util.Logger.Warn("could not link GitHub issue")
			}
		}
	}
	if viper.GetString("mail.host") != "" {
		go notifyMail(e, l)
	}
	if viper.GetString("nsq.host") != "" {
		go notifyQueue(l)
	}
}
